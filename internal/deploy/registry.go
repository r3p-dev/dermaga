package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	registryRequestTimeout = 15 * time.Second
	maxRegistryRedirects   = 3
	maxManifestBytes       = 4 << 20   // 4 MiB
	maxTokenBytes          = 256 << 10 // 256 KiB
	maxConfigBlobBytes     = 1 << 20   // 1 MiB
)

var sha256DigestRegex = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ParsedImageRef holds a normalized OCI image reference (IMG-2).
type ParsedImageRef struct {
	Original     string `json:"original"`
	Normalized   string `json:"normalized"` // without digest, e.g. "<registry>/<repo>:<tag>"
	RegistryHost string `json:"registry_host"`
	DisplayReg   string `json:"display_registry"`
	Repository   string `json:"repository"`
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
}

// ImageInspectResult is returned by InspectImage (IMG-2, IMG-3, IMG-4).
type ImageInspectResult struct {
	ImageRef      string `json:"image_ref"`
	Digest        string `json:"digest"`
	PinnedRef     string `json:"pinned_ref"`
	SuggestedPort int    `json:"suggested_port,omitempty"`
}

// ParseImageRef validates and normalizes an OCI image reference (IMG-2).
func ParseImageRef(raw string) (ParsedImageRef, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedImageRef{}, errors.New("image reference is required")
	}
	if strings.ContainsAny(s, " \t\r\n\x00`'\"$;|&<>\\") {
		return ParsedImageRef{}, errors.New("image reference contains invalid characters")
	}
	if strings.Contains(s, "://") {
		return ParsedImageRef{}, errors.New("image reference must not include a URL scheme")
	}

	var digest string
	namePart := s
	if idx := strings.Index(s, "@"); idx >= 0 {
		digest = s[idx+1:]
		namePart = s[:idx]
		if !sha256DigestRegex.MatchString(digest) {
			return ParsedImageRef{}, fmt.Errorf("invalid digest %q: must be sha256:<64 hex chars>", digest)
		}
	}

	var tag string
	lastSlash := strings.LastIndex(namePart, "/")
	lastColon := strings.LastIndex(namePart, ":")
	if lastColon > lastSlash {
		tag = namePart[lastColon+1:]
		namePart = namePart[:lastColon]
		if tag == "" {
			return ParsedImageRef{}, errors.New("image tag must not be empty")
		}
	}

	if tag == "" && digest == "" {
		return ParsedImageRef{}, errors.New("image reference must include a tag (e.g. :1.27) or @sha256: digest")
	}

	parts := strings.Split(namePart, "/")
	if len(parts) == 0 || namePart == "" {
		return ParsedImageRef{}, errors.New("image repository is required")
	}

	displayReg := "docker.io"
	registryHost := "registry-1.docker.io"
	var repo string

	first := parts[0]
	if len(parts) > 1 && (strings.Contains(first, ".") || strings.Contains(first, ":") || first == "localhost") {
		if first == "localhost" || strings.Contains(first, ":") {
			return ParsedImageRef{}, errors.New("only public HTTPS registries on standard port 443 are supported")
		}
		displayReg = first
		if displayReg == "docker.io" || displayReg == "index.docker.io" {
			displayReg = "docker.io"
			registryHost = "registry-1.docker.io"
		} else {
			registryHost = displayReg
		}
		repo = strings.Join(parts[1:], "/")
	} else {
		repo = namePart
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}

	if repo == "" || strings.HasPrefix(repo, "/") || strings.HasSuffix(repo, "/") {
		return ParsedImageRef{}, errors.New("invalid image repository path")
	}

	normalized := displayReg + "/" + repo
	if tag != "" {
		normalized += ":" + tag
	}

	return ParsedImageRef{
		Original:     s,
		Normalized:   normalized,
		RegistryHost: registryHost,
		DisplayReg:   displayReg,
		Repository:   repo,
		Tag:          tag,
		Digest:       digest,
	}, nil
}

// RegistryClient queries public HTTPS OCI Distribution v2 registries using the Go stdlib (DEC-55).
type RegistryClient struct {
	transport    http.RoundTripper
	hostOverride map[string]string // test-only: maps registryHost -> httptest host:port
}

// NewRegistryClient constructs a RegistryClient using default HTTPS transport.
func NewRegistryClient() *RegistryClient {
	return &RegistryClient{}
}

func (c *RegistryClient) newHTTPClient(allowedAuthHost string) *http.Client {
	return &http.Client{
		Timeout:   registryRequestTimeout,
		Transport: c.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRegistryRedirects {
				return fmt.Errorf("registry redirect limit (%d) exceeded", maxRegistryRedirects)
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing non-HTTPS redirect to %s", req.URL.Scheme)
			}
			if allowedAuthHost == "" || !strings.EqualFold(req.URL.Host, allowedAuthHost) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

func (c *RegistryClient) endpointHost(registryHost string) string {
	if c.hostOverride != nil {
		if h, ok := c.hostOverride[registryHost]; ok {
			return h
		}
	}
	return registryHost
}

// InspectImage resolves the pinned sha256 digest and optional EXPOSE port for a public OCI image (IMG-2, IMG-3, IMG-4).
func (c *RegistryClient) InspectImage(ctx context.Context, rawRef string) (ImageInspectResult, error) {
	parsed, err := ParseImageRef(rawRef)
	if err != nil {
		return ImageInspectResult{}, err
	}

	ref := parsed.Tag
	if ref == "" {
		ref = parsed.Digest
	}

	accept := strings.Join([]string{
		"application/vnd.oci.image.index.v1+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.v2+json",
	}, ", ")

	host := c.endpointHost(parsed.RegistryHost)
	manifestURL := fmt.Sprintf("https://%s/v2/%s/manifests/%s", host, parsed.Repository, url.PathEscape(ref))

	digest, body, token, err := c.fetchManifest(ctx, http.MethodGet, manifestURL, host, accept, "")
	if err != nil {
		return ImageInspectResult{}, err
	}
	if !sha256DigestRegex.MatchString(digest) {
		return ImageInspectResult{}, fmt.Errorf("registry returned invalid digest %q", digest)
	}
	if parsed.Digest != "" && parsed.Digest != digest {
		return ImageInspectResult{}, fmt.Errorf("resolved digest %s does not match requested digest %s", digest, parsed.Digest)
	}

	port := c.extractSuggestedPort(ctx, host, parsed.Repository, body, token)
	pinnedRef := parsed.Normalized + "@" + digest

	return ImageInspectResult{
		ImageRef:      parsed.Normalized,
		Digest:        digest,
		PinnedRef:     pinnedRef,
		SuggestedPort: port,
	}, nil
}

func (c *RegistryClient) fetchManifest(ctx context.Context, method, targetURL, authHost, accept, token string) (string, []byte, string, error) {
	resp, body, err := c.doBounded(ctx, method, targetURL, authHost, accept, token, maxManifestBytes)
	if err != nil {
		return "", nil, token, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		if challenge == "" {
			return "", nil, "", errors.New("registry authentication required (private images are not supported)")
		}
		tok, err := c.fetchBearerToken(ctx, challenge)
		if err != nil {
			return "", nil, "", err
		}
		token = tok
		resp, body, err = c.doBounded(ctx, method, targetURL, authHost, accept, token, maxManifestBytes)
		if err != nil {
			return "", nil, token, err
		}
	}

	if err := mapRegistryStatus(resp.StatusCode); err != nil {
		return "", nil, token, err
	}

	digest := strings.TrimSpace(resp.Header.Get("Docker-Content-Digest"))
	if digest == "" && len(body) > 0 {
		sum := sha256.Sum256(body)
		digest = "sha256:" + hex.EncodeToString(sum[:])
	}
	return digest, body, token, nil
}

func (c *RegistryClient) doBounded(ctx context.Context, method, targetURL, authHost, accept, token string, maxBytes int64) (*http.Response, []byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, registryRequestTimeout)
	defer cancel()

	u, err := url.Parse(targetURL)
	if err != nil || u.Scheme != "https" {
		return nil, nil, errors.New("only HTTPS registries are supported")
	}

	req, err := http.NewRequestWithContext(reqCtx, method, targetURL, nil)
	if err != nil {
		return nil, nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" && strings.EqualFold(u.Host, authHost) {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := c.newHTTPClient(authHost)
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("registry request failed: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, nil, fmt.Errorf("reading registry response: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, nil, fmt.Errorf("registry response exceeds %d byte limit", maxBytes)
	}
	return resp, body, nil
}

func (c *RegistryClient) fetchBearerToken(ctx context.Context, header string) (string, error) {
	params := parseBearerChallenge(header)
	realm := params["realm"]
	if realm == "" {
		return "", errors.New("registry authentication required (private images are not supported)")
	}
	u, err := url.Parse(realm)
	if err != nil || u.Scheme != "https" {
		return "", errors.New("refusing non-HTTPS registry token realm")
	}
	q := u.Query()
	if svc := params["service"]; svc != "" {
		q.Set("service", svc)
	}
	if scope := params["scope"]; scope != "" {
		q.Set("scope", scope)
	}
	u.RawQuery = q.Encode()

	resp, body, err := c.doBounded(ctx, http.MethodGet, u.String(), u.Host, "application/json", "", maxTokenBytes)
	if err != nil {
		return "", err
	}
	if err := mapRegistryStatus(resp.StatusCode); err != nil {
		return "", err
	}
	var parsed struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", errors.New("invalid token response from registry")
	}
	tok := parsed.Token
	if tok == "" {
		tok = parsed.AccessToken
	}
	if tok == "" {
		return "", errors.New("registry returned an empty auth token")
	}
	return tok, nil
}

func (c *RegistryClient) extractSuggestedPort(ctx context.Context, host, repo string, manifestBody []byte, token string) int {
	var raw map[string]any
	if json.Unmarshal(manifestBody, &raw) != nil {
		return 0
	}

	// If this is an OCI index or Docker manifest list, pick the current arch's manifest.
	if manifestsRaw, ok := raw["manifests"].([]any); ok && len(manifestsRaw) > 0 {
		targetDigest := pickPlatformManifestDigest(manifestsRaw)
		if targetDigest == "" {
			return 0
		}
		accept := "application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
		mURL := fmt.Sprintf("https://%s/v2/%s/manifests/%s", host, repo, url.PathEscape(targetDigest))
		_, subBody, _, err := c.fetchManifest(ctx, http.MethodGet, mURL, host, accept, token)
		if err != nil {
			return 0
		}
		manifestBody = subBody
	}

	var manifest struct {
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	if json.Unmarshal(manifestBody, &manifest) != nil || !sha256DigestRegex.MatchString(manifest.Config.Digest) {
		return 0
	}

	blobURL := fmt.Sprintf("https://%s/v2/%s/blobs/%s", host, repo, url.PathEscape(manifest.Config.Digest))
	resp, blobBody, err := c.doBounded(ctx, http.MethodGet, blobURL, host, "", token, maxConfigBlobBytes)
	if err != nil || resp.StatusCode != http.StatusOK {
		return 0
	}

	var cfg struct {
		Config struct {
			ExposedPorts map[string]any `json:"ExposedPorts"`
		} `json:"config"`
	}
	if json.Unmarshal(blobBody, &cfg) != nil || len(cfg.Config.ExposedPorts) == 0 {
		return 0
	}

	ports := make([]int, 0, len(cfg.Config.ExposedPorts))
	for k := range cfg.Config.ExposedPorts {
		portStr := strings.Split(k, "/")[0]
		if p, err := strconv.Atoi(portStr); err == nil && p > 0 && p <= 65535 {
			ports = append(ports, p)
		}
	}
	sort.Ints(ports)
	if len(ports) == 1 {
		return ports[0]
	}
	return 0
}

func pickPlatformManifestDigest(manifests []any) string {
	wantArch := runtime.GOARCH
	for _, item := range manifests {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		plat, _ := m["platform"].(map[string]any)
		osName, _ := plat["os"].(string)
		archName, _ := plat["architecture"].(string)
		dig, _ := m["digest"].(string)
		if osName == "linux" && archName == wantArch && sha256DigestRegex.MatchString(dig) {
			return dig
		}
	}
	return ""
}

func parseBearerChallenge(header string) map[string]string {
	out := make(map[string]string)
	idx := strings.Index(strings.ToLower(header), "bearer ")
	if idx < 0 {
		return out
	}
	rest := header[idx+len("bearer "):]
	for _, part := range strings.Split(rest, ",") {
		part = strings.TrimSpace(part)
		eq := strings.Index(part, "=")
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(part[:eq]))
		v := strings.Trim(strings.TrimSpace(part[eq+1:]), `"`)
		out[k] = v
	}
	return out
}

func mapRegistryStatus(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errors.New("registry authentication required (private images are not supported)")
	case status == http.StatusNotFound:
		return errors.New("image or tag not found in registry")
	case status == http.StatusTooManyRequests:
		return errors.New("registry rate limit exceeded; try again shortly")
	default:
		return fmt.Errorf("registry returned HTTP %d", status)
	}
}
