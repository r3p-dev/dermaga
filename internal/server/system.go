package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/access"
	"dermaga/internal/doctor"
)

func (s *Server) doctorChecker() doctor.Checker {
	username, home := "server", ""
	if u, err := user.Current(); err == nil {
		username, home = u.Username, u.HomeDir
	}
	return doctor.Checker{
		Host:      s.cfg.Host,
		Store:     s.cfg.Store,
		MasterKey: s.cfg.MasterKey,
		GitHub:    s.cfg.GitHub,
		DNSLookup: s.cfg.DNSLookup,
		User:      username,
		Home:      home,
	}
}

func (s *Server) handleGetSystem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ver, _ := s.cfg.Store.CurrentVersion(ctx)
	address, _ := s.cfg.Store.GetSetting(ctx, access.SettingAddress)

	podmanVer := s.runTrimmed(ctx, "podman", "version", "--format", "{{.Client.Version}}")
	traefikState := s.runTrimmed(ctx, "systemctl", "--user", "is-active", "traefik.service")
	if traefikState == "" {
		traefikState = "unknown"
	}

	load1, load5, load15 := readLoadAvg()
	memTotal, memAvail, swapTotal, swapUsed := readHostMeminfo()
	rebootReq := false
	if s.cfg.Host != nil {
		if _, err := s.cfg.Host.Stat(doctor.RestartFlag); err == nil {
			rebootReq = true
		}
	}

	var disk DiskUsage
	if s.cfg.Deploy != nil {
		rep := s.cfg.Deploy.DiskUsage(ctx)
		disk = DiskUsage{TotalBytes: rep.TotalBytes, UsedBytes: rep.UsedBytes, AvailBytes: rep.AvailBytes, UsedPercent: rep.UsedPercent}
	}

	writeJSON(w, http.StatusOK, SystemInfoResponse{
		System:            systemName(),
		TraefikVersion:    traefikVersion(),
		Address:           address,
		CPUPercent:        cpuPercent(ctx),
		Version:           s.cfg.Version,
		Commit:            s.cfg.Commit,
		SchemaVer:         ver,
		PodmanVersion:     podmanVer,
		TraefikStatus:     traefikState,
		HostUptimeSec:     readHostUptime(),
		CPUCores:          runtime.NumCPU(),
		Load1m:            load1,
		Load5m:            load5,
		Load15m:           load15,
		MemTotalBytes:     memTotal,
		MemAvailableBytes: memAvail,
		SwapTotalBytes:    swapTotal,
		SwapUsedBytes:     swapUsed,
		RebootRequired:    rebootReq,
		Disk:              disk,
	})
}

// handleGetSystemDetails answers what takes apt and Podman seconds on a busy server, so that the page does
// not wait for it.
func (s *Server) handleGetSystemDetails(w http.ResponseWriter, r *http.Request) {
	updates := make(chan int, 1)
	go func() { updates <- s.countPendingSecurityUpdates(r.Context()) }()
	res := SystemDetailsResponse{Categories: []DiskCategoryInfo{}}
	if s.cfg.Deploy != nil {
		for _, c := range s.cfg.Deploy.DiskBreakdown(r.Context()).Categories {
			res.Categories = append(res.Categories, DiskCategoryInfo{Key: c.Key, Label: c.Label, SizeBytes: c.SizeBytes})
		}
	}
	res.PendingSecurityUpdates = <-updates
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemCleanup(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Deploy == nil {
		writeError(w, http.StatusServiceUnavailable, "deploy engine is unavailable")
		return
	}
	res, err := s.cfg.Deploy.RunCleanup(r.Context(), "panel")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, DiskCleanupResponse{
		BeforeUsedBytes: res.BeforeUsedBytes,
		AfterUsedBytes:  res.AfterUsedBytes,
		FreedBytes:      res.FreedBytes,
	})
}

func (s *Server) handleGetHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.cfg.Host == nil {
		writeJSON(w, http.StatusOK, HealthChecksResponse{
			Checks:    []DoctorCheckResult{},
			CheckedAt: time.Now().UTC().Format(time.RFC3339),
		})
		return
	}
	results := append(s.withoutRestart(ctx, s.doctorChecker().Run(ctx)), s.imageCleanupCheck()...)

	var netOnly []doctor.Result
	checks := make([]DoctorCheckResult, 0, len(results))
	hasFailed := false
	for _, res := range results {
		if res.Status == doctor.Fail {
			hasFailed = true
		}
		if res.Name == "domains dns" || res.Name == "github" {
			netOnly = append(netOnly, res)
		}
		checks = append(checks, DoctorCheckResult{
			Name:   res.Name,
			Status: string(res.Status),
			Detail: res.Detail,
			Fix:    res.Fix,
		})
	}

	s.doctorMu.Lock()
	s.cachedNetChecks = netOnly
	s.doctorMu.Unlock()

	writeJSON(w, http.StatusOK, HealthChecksResponse{
		Checks:    checks,
		HasFailed: hasFailed,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

// imageCleanupCheck reports an image cleanup that kept images because a check failed, so that
// "nothing is ever removed" does not go unseen.
func (s *Server) imageCleanupCheck() []doctor.Result {
	if s.cfg.Deploy == nil {
		return nil
	}
	if w := s.cfg.Deploy.ImageCleanupWarning(); w != "" {
		return []doctor.Result{{Name: "image cleanup", Status: doctor.Warn, Detail: w,
			Fix: "Unused images stay on disk until a cleanup can check them again. Run: journalctl --user -u dermaga.service"}}
	}
	return nil
}

// serverWarnings collects fast local doctor failures, cached network doctor failures,
// low disk warnings, expiring certificates, and crashing apps for Dashboard DASH-3.
func (s *Server) serverWarnings(ctx context.Context) []ServerWarning {
	var out []ServerWarning

	local := s.withoutRestart(ctx, s.doctorChecker().RunLocal(ctx))
	s.doctorMu.Lock()
	cachedNet := append([]doctor.Result(nil), s.cachedNetChecks...)
	s.doctorMu.Unlock()

	for _, res := range append(append(local, cachedNet...), s.imageCleanupCheck()...) {
		if res.Status == doctor.OK {
			continue
		}
		if res.Name == "disk" {
			sev := "warn"
			if res.Status == doctor.Fail {
				sev = "fail"
			}
			out = append(out, ServerWarning{
				Category: "disk",
				Severity: sev,
				Message:  fmt.Sprintf("Disk usage is %s. %s", res.Detail, res.Fix),
				Href:     "/server",
			})
			continue
		}
		if res.Name == "certificates" {
			continue // surfaced with per-domain detail via CertificateWarnings below
		}
		sev := "warn"
		if res.Status == doctor.Fail {
			sev = "fail"
		}
		out = append(out, ServerWarning{
			Category: "doctor",
			Severity: sev,
			Message:  fmt.Sprintf("%s: %s", res.Name, res.Detail),
			Href:     "/server",
		})
	}

	for _, cw := range s.certificateWarnings(ctx) {
		out = append(out, ServerWarning{
			Category: "certificate",
			Severity: "warn",
			Message:  cw,
			Href:     "/apps",
		})
	}

	if s.cfg.Deploy != nil {
		if apps, err := s.cfg.Store.ListApps(ctx); err == nil {
			for _, a := range apps {
				if a.ActiveReleaseID == nil {
					continue
				}
				dep, err := s.cfg.Store.GetDeployment(ctx, *a.ActiveReleaseID)
				if err != nil {
					continue
				}
				if st := s.cfg.Deploy.AppRuntimeStatus(ctx, a, dep); st.State == "crash_loop" {
					out = append(out, ServerWarning{
						Category: "app",
						Severity: "fail",
						Message:  fmt.Sprintf("%s is in a crash loop.", a.DisplayName),
						Href:     "/apps/" + a.ID,
					})
				}
			}
		}
	}

	if out == nil {
		out = []ServerWarning{}
	}
	return out
}

func (s *Server) runTrimmed(ctx context.Context, name string, args ...string) string {
	if s.cfg.Host == nil {
		return ""
	}
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := s.cfg.Host.RunCommand(qctx, name, args...)
	if err != nil && len(out) == 0 {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (s *Server) countPendingSecurityUpdates(ctx context.Context) int {
	if s.cfg.Host == nil {
		return 0
	}
	qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, _ := s.cfg.Host.RunCommand(qctx, "apt-get", "-s", "-o", "Debug::NoLocking=true", "upgrade")
	count := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "Inst ") && strings.Contains(strings.ToLower(line), "security") {
			count++
		}
	}
	return count
}

func readHostUptime() int64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || secs < 0 {
		return 0
	}
	return int64(secs)
}

// cpuPercent measures the processors for a moment: /proc/stat only counts since the start.
func cpuPercent(ctx context.Context) int {
	total1, idle1 := readCPUTimes()
	select {
	case <-ctx.Done():
		return 0
	case <-time.After(200 * time.Millisecond):
	}
	total2, idle2 := readCPUTimes()
	if total2 <= total1 {
		return 0
	}
	return int(100 - 100*(idle2-idle1)/(total2-total1))
}

func readCPUTimes() (total, idle int64) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	line, _, _ := strings.Cut(string(raw), "\n") // cpu user nice system idle iowait irq softirq steal …
	for i, f := range strings.Fields(line) {
		if i == 0 || i > 8 {
			continue
		}
		n, _ := strconv.ParseInt(f, 10, 64)
		total += n
		if i == 4 || i == 5 {
			idle += n
		}
	}
	return total, idle
}

func readLoadAvg() (l1, l5, l15 string) {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return "0.00", "0.00", "0.00"
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 3 {
		return "0.00", "0.00", "0.00"
	}
	return fields[0], fields[1], fields[2]
}

func readHostMeminfo() (memTotal, memAvail, swapTotal, swapUsed int64) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, 0, 0
	}
	var swapFree int64
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		valKB, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		valBytes := valKB * 1024
		switch fields[0] {
		case "MemTotal:":
			memTotal = valBytes
		case "MemAvailable:":
			memAvail = valBytes
		case "SwapTotal:":
			swapTotal = valBytes
		case "SwapFree:":
			swapFree = valBytes
		}
	}
	if swapTotal > swapFree {
		swapUsed = swapTotal - swapFree
	}
	return memTotal, memAvail, swapTotal, swapUsed
}
