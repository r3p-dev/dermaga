package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// MaxEnvExampleBytes bounds the size of a .env.example file read from GitHub (APP-15).
const MaxEnvExampleBytes = 64 << 10

var (
	ErrInvalidBuildContext = errors.New("build context must be a relative path without '..'")
	ErrEnvExampleTooLarge  = errors.New(".env.example exceeds the 64 KiB limit")
	ErrEnvExampleNotFile   = errors.New(".env.example path is not a regular file")
	ErrBranchNotFound      = errors.New("branch not found")
	ErrRepoNoAccess        = errors.New("no access to the repository")
	ErrRateLimited         = errors.New("GitHub rate limit (try later)")
)

// EnvExampleFile is the raw result of reading .env.example from a repository.
type EnvExampleFile struct {
	Found   bool
	Path    string
	Content string
}

// ValidateBuildContext normalizes a build context path for GitHub contents lookups.
// Empty or "." means repository root; absolute paths and ".." segments are rejected.
func ValidateBuildContext(raw string) (string, error) {
	ctx := strings.TrimSpace(raw)
	if ctx == "" || ctx == "." {
		return "", nil
	}
	if strings.HasPrefix(ctx, "/") || strings.Contains(ctx, "\\") {
		return "", ErrInvalidBuildContext
	}
	parts := strings.Split(ctx, "/")
	for _, seg := range parts {
		if seg == ".." {
			return "", ErrInvalidBuildContext
		}
	}
	cleaned := path.Clean(ctx)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", ErrInvalidBuildContext
	}
	return cleaned, nil
}

// ReadEnvExample reads .env.example from owner/repo at branch (read-only via GitHub App).
// When buildContext is a subfolder, it checks "<buildContext>/.env.example" first and falls back
// to ".env.example" at the repository root. It returns Found: false ONLY after confirming that the
// branch is still readable; missing branches, lost access, rate limits, and 5xx errors return errors.
func (c *Client) ReadEnvExample(
	ctx context.Context,
	appID int64,
	pemBytes []byte,
	installationID int64,
	owner, repo, branch, buildContext string,
) (EnvExampleFile, error) {
	cleanedCtx, err := ValidateBuildContext(buildContext)
	if err != nil {
		return EnvExampleFile{}, err
	}
	token, _, err := c.CreateInstallationToken(ctx, appID, pemBytes, installationID, []string{repo})
	if err != nil {
		return EnvExampleFile{}, fmt.Errorf("minting installation token: %w", err)
	}

	candidates := []string{".env.example"}
	if cleanedCtx != "" {
		candidates = []string{cleanedCtx + "/.env.example", ".env.example"}
	}

	for _, candidate := range candidates {
		file, found, err := c.readRegularFile(ctx, token, owner, repo, candidate, branch, MaxEnvExampleBytes)
		if err != nil {
			return EnvExampleFile{}, err
		}
		if found {
			return EnvExampleFile{Found: true, Path: candidate, Content: file}, nil
		}
	}

	// Confirm the branch is still readable so a missing branch or removed repo access is never
	// reported as "missing .env.example".
	if err := c.checkBranchExists(ctx, token, owner, repo, branch); err != nil {
		return EnvExampleFile{}, err
	}
	return EnvExampleFile{Found: false}, nil
}

func (c *Client) checkBranchExists(ctx context.Context, token, owner, repo, branch string) error {
	endpoint := fmt.Sprintf("%s/repos/%s/%s/branches/%s",
		c.apiBase(), url.PathEscape(owner), url.PathEscape(repo), escapeRepoPath(branch))
	var out json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, endpoint, "token "+token, nil, &out); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			// Check whether the repository itself is still accessible to return an accurate reason.
			repoURL := fmt.Sprintf("%s/repos/%s/%s", c.apiBase(), url.PathEscape(owner), url.PathEscape(repo))
			var repoRaw json.RawMessage
			if rErr := c.doJSON(ctx, http.MethodGet, repoURL, "token "+token, nil, &repoRaw); rErr != nil {
				var rAPI *APIError
				if errors.As(rErr, &rAPI) && (rAPI.StatusCode == http.StatusNotFound || rAPI.StatusCode == http.StatusForbidden) {
					return fmt.Errorf("%w: %v", ErrRepoNoAccess, rErr)
				}
				return rErr
			}
			return fmt.Errorf("%w: %v", ErrBranchNotFound, err)
		}
		return err
	}
	return nil
}

func (c *Client) readRegularFile(ctx context.Context, token, owner, repo, filePath, ref string, maxBytes int) (string, bool, error) {
	escapedPath := escapeRepoPath(filePath)
	endpoint := fmt.Sprintf("%s/repos/%s/%s/contents/%s?ref=%s",
		c.apiBase(), url.PathEscape(owner), url.PathEscape(repo), escapedPath, url.QueryEscape(ref))

	var raw json.RawMessage
	if err := c.doJSON(ctx, http.MethodGet, endpoint, "token "+token, nil, &raw); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return "", false, nil
		}
		return "", false, err
	}

	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		return "", false, ErrEnvExampleNotFile
	}

	var resp struct {
		Type     string `json:"type"`
		Size     int    `json:"size"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", false, fmt.Errorf("decoding contents response: %w", err)
	}
	if resp.Type != "file" {
		return "", false, ErrEnvExampleNotFile
	}
	if resp.Size > maxBytes {
		return "", false, ErrEnvExampleTooLarge
	}
	if resp.Encoding != "base64" {
		return "", false, ErrEnvExampleTooLarge
	}
	cleaned := strings.ReplaceAll(resp.Content, "\n", "")
	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return "", false, fmt.Errorf("decoding base64 content: %w", err)
	}
	if len(decoded) > maxBytes {
		return "", false, ErrEnvExampleTooLarge
	}
	return string(decoded), true, nil
}
