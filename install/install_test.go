// Package install tests install.sh against a fake host: every system command is a stub in PATH
// that logs its arguments, and every system path lives under a temporary root.
package install

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	testKey     = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINJv3vGKVFTDzTwjwFX0ErVbqrbgJvZ3HQvpyiTREEP3 laptop"
	testKeyFP   = "SHA256:/YP4UiFdZmHcBclJhRGwdK0GVnCn7KJDavRQWOUpdO8"
	testVersion = "v0.0.0-test"
	// testPassword is the one password (INST-14); it must never show up in argv, output or files left behind.
	testPassword = "correct horse battery staple"
)

// fakeBin is a stand-in dermaga binary: the installer runs the verified download for the panel
// domain's DNS check (INST-13) before it changes anything. $STUB/dns_wrong makes the check fail.
func fakeBin(tag string) string {
	return "#!/usr/bin/env bash\n# " + tag + "\n" + `echo "dermaga-bin $*" >>"$STUB/calls.log"
case $1 in
  check-domain)
    if [[ -e $STUB/dns_wrong ]]; then
      echo "Create this DNS record, then run the same command again:"
      echo "  A  panel.example.com  ->  192.168.122.217"
      exit 1
    fi ;;
esac
exit 0
`
}

var fakeBinary = fakeBin("fake dermaga binary")

// stubs maps a command to the bash body of its stub. $ROOT is the fake root, $STUB the stub
// directory (state files live there). Commands not listed only log and succeed.
var stubs = map[string]string{
	// sshd -T reports the Port lines of dermaga's drop-in (22 without one); -t fails on demand.
	"sshd": `
case "$1" in
  -t) [[ ! -e $STUB/sshd_t_fails ]] ;;
  -T)
    f=$ROOT/etc/ssh/sshd_config.d/00-dermaga.conf
    if [[ -f $f ]]; then awk '$1 == "Port" {print "port " $2}' "$f"; else echo "port 22"; fi
    if [[ $* == *lport=* ]]; then echo "passwordauthentication no"; echo "permitrootlogin no"; fi ;;
esac`,
	// ss: sshd listens on live_ssh_ports (or configured ports) unless told not to; port 80 busy on demand.
	"ss": `
if [[ $* == *":80 or"* ]]; then [[ -e $STUB/port80_busy ]] && echo 'LISTEN 0 511 0.0.0.0:80 0.0.0.0:* users:(("nginx",pid=1,fd=6))'; exit 0; fi
if [[ -f $STUB/live_ssh_ports ]]; then
  ports=$(cat "$STUB/live_ssh_ports")
else
  f=$ROOT/etc/ssh/sshd_config.d/00-dermaga.conf
  if [[ -f $f ]]; then ports=$(awk '$1 == "Port" {print $2}' "$f"); else ports=22; fi
fi
p=$(sed -n 's/.*sport = :\([0-9]*\).*/\1/p' <<<"$*")
if [[ -n $p ]]; then
  [[ -e $STUB/sshd_never_listens_$p ]] && exit 0
  grep -qx "$p" <<<"$ports" && echo "LISTEN 0 128 0.0.0.0:$p 0.0.0.0:* users:((\"sshd\",pid=7,fd=3))"
else
  for lp in $ports; do
    [[ -e $STUB/sshd_never_listens_$lp ]] && continue
    echo "LISTEN 0 128 0.0.0.0:$lp 0.0.0.0:* users:((\"sshd\",pid=7,fd=3))"
  done
fi
exit 0`,
	"nft": `
case "$1" in
  list)
    if [[ -f $STUB/live_nft.conf ]]; then
      cat "$STUB/live_nft.conf"
    elif [[ -f $ROOT/etc/nftables.conf ]]; then
      cat "$ROOT/etc/nftables.conf"
    fi
    [[ -f $STUB/extra_nft_table ]] && cat "$STUB/extra_nft_table"
    ;;
  delete)
    echo "$*" >>"$STUB/nft_deleted"
    [[ -f $STUB/extra_nft_table && $(head -n1 "$STUB/extra_nft_table") == "table $3 $4 {" ]] && rm "$STUB/extra_nft_table"
    ;;
esac
exit 0`,
	"journalctl": `cat "$STUB/journal.txt" 2>/dev/null; exit 0`,
	"curl": `
out=""; url=""
while (($#)); do case $1 in -o) out=$2; shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac; done
src=$STUB/downloads/${url##*/}
[[ -f $src ]] || exit 22
if [[ -n $out ]]; then cp "$src" "$out"; else cat "$src"; fi`,
	"systemctl": `
state=$STUB/active_units
case "$*" in
  *"is-active --quiet ssh.socket"*) exit 1 ;;
  *is-active*) u=${@: -1}; grep -qxF "$u" "$state" 2>/dev/null ;;
  *"show -p ActiveState --value"*)
    u=${@: -1}; if grep -qxF "$u" "$state" 2>/dev/null; then echo active; else echo inactive; fi ;;
  "reload ssh.service")
    n=$(ls "$STUB"/reload-*.conf 2>/dev/null | wc -l)
    cp "$ROOT/etc/ssh/sshd_config.d/00-dermaga.conf" "$STUB/reload-$((n + 1)).conf" 2>/dev/null || touch "$STUB/reload-$((n + 1)).conf"
    if [[ ! -e $STUB/sshd_keeps_stale_ports ]]; then
      awk '$1 == "Port" {print $2}' "$ROOT/etc/ssh/sshd_config.d/00-dermaga.conf" >"$STUB/live_ssh_ports" 2>/dev/null || true
    fi ;;
  "start nftables.service"|"reload nftables.service")
    echo "nftables.service" >>"$state"
    if [[ ! -e $STUB/nft_keeps_stale_rules ]]; then
      cp "$ROOT/etc/nftables.conf" "$STUB/live_nft.conf" 2>/dev/null || true
    fi ;;
  start*|restart*) echo "${@: -1}" >>"$state" ;;
  "add-wants multi-user.target network-online.target") mkdir -p "$ROOT/etc/systemd/system/multi-user.target.wants"; touch "$ROOT/etc/systemd/system/multi-user.target.wants/network-online.target" ;;
esac
exit 0`,
	"id": `
[[ $1 == -u ]] && { echo 1001; exit 0; }
[[ -e $STUB/user_exists ]]`,
	"useradd":    `touch "$STUB/user_exists"`,
	"loginctl":   `mkdir -p "$ROOT/var/lib/systemd/linger" && touch "$ROOT/var/lib/systemd/linger/server"`,
	"passwd":     `if [[ $1 == -S ]]; then [[ -e $STUB/passwd_set ]] && echo "server P" || echo "server L"; else read -r a; read -r b; [[ $a == "$b" ]] && touch "$STUB/passwd_set"; fi`,
	"dpkg":       `[[ $1 == -s && -e $STUB/pkgs_installed && $2 != chrony ]]`,
	"apt-get":    `[[ $* == *install* ]] && touch "$STUB/pkgs_installed"; exit 0`,
	"ssh-keygen": `[[ $1 == -A ]] && exit 0; exec ` + "REAL_SSH_KEYGEN" + ` "$@"`,
	// Ownership is the fake host's, not the test runner's: chown records it, stat -c %U reads it back
	// and a path nobody chowned is root's, as for a root installer (CI runs the tests as user server).
	"chown": `[[ $1 == -* ]] && shift; o=${1%%:*}; shift; for p in "$@"; do printf '%s\t%s\n' "$p" "$o" >>"$STUB/owners"; done`,
	"stat": `
if [[ $1 == -c && $2 == %U ]]; then
  o=$(awk -F '\t' -v p="$3" '$1 == p {o = $2} END {print o}' "$STUB/owners" 2>/dev/null)
  echo "${o:-root}"; exit 0
fi
exec ` + "REAL_STAT" + ` "$@"`,
	"timedatectl": `[[ $1 == show ]] && echo yes; exit 0`,
	"ip": `
case "$*" in
  "-o route show default") echo "default via 192.168.122.1 dev enp1s0 proto dhcp src 192.168.122.217 metric 100" ;;
  "-o -4 addr show dev enp1s0 scope global") echo "2: enp1s0    inet ${TEST_IPV4:-192.168.122.217}/24 brd 192.168.122.255 scope global dynamic enp1s0" ;;
esac`,
	"runuser": `
case "$*" in
  *"dermaga version"*) echo "dermaga version v0.10.0-rc.1 (commit abc1234)" ;;
  *"update apply -h"*) [[ -e $STUB/no_update_command ]] && exit 1 ;;
  *"update apply"*) [[ -e $STUB/update_apply_fails ]] && { echo "restored: the new version did not answer within 1m0s"; exit 1; } ;;
  *"install-state"*) if [[ -e $STUB/admin_set ]]; then echo admin_password=yes; else echo admin_password=no; fi
    [[ -e $STUB/panel_domain ]] && echo "panel_domain=$(cat "$STUB/panel_domain")"
    [[ $* == *"--domain "* && -e $STUB/domain_owner ]] && echo "domain_owner=$(cat "$STUB/domain_owner")" ;;
  *"admin set-password"*) cat >"$STUB/admin_password"; touch "$STUB/admin_set" ;;
  *"install-settings"*) for ((i = 1; i <= $#; i++)); do [[ ${!i} == --panel-domain ]] && { j=$((i + 1)); echo "${!j}" >"$STUB/panel_domain"; }; done ;;
  *"dermaga panel"*) echo "LAPTOP COMMAND FROM dermaga panel"; echo 'Lost this? Run ` + "`dermaga panel`" + ` on the server.' ;;
  *"dermaga doctor"*) echo "[OK  ] traefik        traefik.service is active" ;;
esac
exit 0`,
	"sleep":    `exit 0`,
	"chpasswd": `cat >"$STUB/chpasswd_input"; touch "$STUB/passwd_set"`,
}

// stubbed are the commands that only log; real coreutils, awk, sed, grep and ssh stay real.
var stubbed = []string{"usermod", "modprobe", "fail2ban-client", "visudo"}

type fakeServer struct {
	t     *testing.T
	root  string
	stub  string
	tty   string
	env   []string
	files map[string]string // relative to root, written before the run
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	realKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen not installed")
	}
	realStat, err := exec.LookPath("stat")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := &fakeServer{t: t, root: filepath.Join(dir, "root"), stub: filepath.Join(dir, "stub"), tty: filepath.Join(dir, "tty")}
	bin := filepath.Join(s.stub, "bin")
	for _, d := range []string{bin, filepath.Join(s.stub, "downloads"), filepath.Join(s.root, "etc/ssh/sshd_config.d"),
		filepath.Join(s.root, "run/systemd/system"), filepath.Join(s.root, "home/server"), filepath.Join(s.root, "home/debian/.ssh"),
		filepath.Join(s.root, "root/.ssh"), filepath.Join(s.root, "run/user/1001"), filepath.Join(s.root, "var/log")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	// The user manager's bus must be a socket for the installer to continue.
	l, err := net.Listen("unix", filepath.Join(s.root, "run/user/1001/bus"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })

	write := func(path, body string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range stubs {
		body = strings.ReplaceAll(body, "REAL_SSH_KEYGEN", realKeygen)
		body = strings.ReplaceAll(body, "REAL_STAT", realStat)
		write(filepath.Join(bin, name), "#!/usr/bin/env bash\necho \""+name+" $*\" >>\"$STUB/calls.log\"\n"+body+"\n", 0755)
	}
	for _, name := range stubbed {
		write(filepath.Join(bin, name), "#!/usr/bin/env bash\necho \""+name+" $*\" >>\"$STUB/calls.log\"\n", 0755)
	}

	sum := sha256.Sum256([]byte(fakeBinary))
	write(filepath.Join(s.stub, "downloads/dermaga-linux-amd64"), fakeBinary, 0644)
	write(filepath.Join(s.stub, "downloads/checksums.txt"), hex.EncodeToString(sum[:])+"  dermaga-linux-amd64\n0000000000000000000000000000000000000000000000000000000000000000  dermaga-linux-arm64\n", 0644)

	s.files = map[string]string{
		"etc/os-release":                   "ID=debian\nVERSION_ID=\"13\"\n",
		"home/debian/.ssh/authorized_keys": testKey + "\n",
	}
	s.env = append(os.Environ(),
		"PATH="+bin+":"+os.Getenv("PATH"),
		"DERMAGA_TEST_ROOT="+s.root,
		"DERMAGA_TEST_TTY="+s.tty,
		"STUB="+s.stub,
		"ROOT="+s.root,
		"SUDO_USER=debian",
		"SSH_CONNECTION=192.168.122.1 51000 192.168.122.217 22",
	)
	return s
}

// journal makes sshd's log contain these lines.
func (s *fakeServer) journal(lines ...string) {
	s.writeStub("journal.txt", strings.Join(lines, "\n")+"\n")
}

func (s *fakeServer) writeStub(name, body string) {
	if err := os.WriteFile(filepath.Join(s.stub, name), []byte(body), 0644); err != nil {
		s.t.Fatal(err)
	}
}

// newLoginOn4222 is what sshd logs (LogLevel VERBOSE) when server logs in on the new port; the
// format is copied from dermaga-vm (testdata/journal_vm_verbose.txt).
var newLoginOn4222 = []string{
	`Connection from 192.168.122.1 port 37160 on 192.168.122.217 port 4222 rdomain ""`,
	`Accepted publickey for server from 192.168.122.1 port 37160 ssh2: ED25519 ` + testKeyFP,
}

// run executes a stamped copy of install.sh, the way the release workflow stamps it.
func (s *fakeServer) run(ttyInput string, args ...string) (string, error) {
	s.t.Helper()
	for rel, body := range s.files {
		p := filepath.Join(s.root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			s.t.Fatal(err)
		}
	}
	s.files = map[string]string{}
	if err := os.WriteFile(s.tty, []byte(ttyInput), 0600); err != nil {
		s.t.Fatal(err)
	}
	src, err := os.ReadFile("install.sh")
	if err != nil {
		s.t.Fatal(err)
	}
	script := filepath.Join(s.stub, "install.sh")
	if err := os.WriteFile(script, []byte(strings.Replace(string(src), "__DERMAGA_VERSION__", testVersion, 1)), 0755); err != nil {
		s.t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(s.stub, "calls.log"))
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = s.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (s *fakeServer) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(s.root, rel))
	if err != nil {
		return ""
	}
	return string(b)
}

// owner is the fake host's owner of a path under root: the last chown, else root.
func (s *fakeServer) owner(rel string) string {
	b, _ := os.ReadFile(filepath.Join(s.stub, "owners"))
	o := "root"
	for _, l := range strings.Split(string(b), "\n") {
		if p, who, ok := strings.Cut(l, "\t"); ok && p == filepath.Join(s.root, rel) {
			o = who
		}
	}
	return o
}

func (s *fakeServer) calls() string {
	b, _ := os.ReadFile(filepath.Join(s.stub, "calls.log"))
	return string(b)
}

func (s *fakeServer) reloads() []string {
	var out []string
	for i := 1; ; i++ {
		b, err := os.ReadFile(filepath.Join(s.stub, fmt.Sprintf("reload-%d.conf", i)))
		if err != nil {
			return out
		}
		out = append(out, string(b))
	}
}

func (s *fakeServer) config(lines ...string) string {
	p := filepath.Join(s.stub, "install.conf")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		s.t.Fatal(err)
	}
	return p
}

func (s *fakeServer) automated(extra ...string) []string {
	return []string{"--config", s.config(append([]string{
		`SSH_PUBLIC_KEY="` + testKey + `"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes",
		"PANEL_DOMAIN=panel.example.com", "PANEL_PASSWORD_FILE=" + s.passwordFile()}, extra...)...), "--yes"}
}

// passwordFile writes the --yes password file (INST-14) and returns its path.
func (s *fakeServer) passwordFile() string {
	p := filepath.Join(s.stub, "panel-password")
	if err := os.WriteFile(p, []byte(testPassword+"\n"), 0600); err != nil {
		s.t.Fatal(err)
	}
	return p
}

const dropin = "etc/ssh/sshd_config.d/00-dermaga.conf"

// INST-4, LOCK-1…LOCK-4, INST-9, INST-12: the automated path from a fresh server.
func TestInstallFreshServer(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	out, err := s.run("", s.automated()...)
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}

	reloads := s.reloads()
	if len(reloads) != 2 {
		t.Fatalf("expected 2 sshd reloads (open, then close), got %d\n%s", len(reloads), out)
	}
	if !strings.Contains(reloads[0], "Port 22\nPort 4222\n") || !strings.Contains(reloads[0], "Match LocalPort 4222\n    AllowUsers server") {
		t.Errorf("LOCK-1: first reload must keep port 22 and add 4222 for server only:\n%s", reloads[0])
	}
	final := s.read(dropin)
	if reloads[1] != final || strings.Contains(final, "Port 22") || !strings.Contains(final, "Port 4222\nPermitRootLogin no\nPasswordAuthentication no") {
		t.Errorf("LOCK-4: final sshd config:\n%s", final)
	}
	calls := s.calls()
	if strings.Index(calls, "sshd -t") > strings.Index(calls, "systemctl reload ssh.service") {
		t.Error("sshd -t must run before the reload")
	}
	if nft := s.read("etc/nftables.conf"); !strings.Contains(nft, "tcp dport { 4222 } accept") || strings.Contains(nft, "dport { 22") {
		t.Errorf("HOST-3: final firewall:\n%s", nft)
	}
	if f2b := s.read("etc/fail2ban/jail.d/90-dermaga.local"); !strings.Contains(f2b, "port = 4222\n") {
		t.Errorf("HOST-4: fail2ban jail:\n%s", f2b)
	}
	// HOST-8: panel logins, from the dermaga user unit's journal (M12 spike 1), on 80/443 only
	if f2b := s.read("etc/fail2ban/jail.d/90-dermaga.local"); !strings.Contains(f2b, "[dermaga-panel]\nenabled = true\nbackend = systemd[journalflags=1]\n"+
		"journalmatch = _SYSTEMD_USER_UNIT=dermaga.service _UID=1001\nfilter = dermaga-panel\n"+
		"port = 80,443\nprotocol = tcp,udp\nmaxretry = 10\nfindtime = 10m\nbantime = 1h\nbantime.increment = false\n") {
		t.Errorf("HOST-8: dermaga-panel jail:\n%s", f2b)
	}
	// fail2ban reads a journal entry as "<host> dermaga[<pid>]: <message>" (dermaga-vm, v0.11.0-rc.1 matched 0 lines)
	if filter := s.read("etc/fail2ban/filter.d/dermaga-panel.conf"); !strings.Contains(filter, "before = common.conf\n") ||
		!strings.Contains(filter, "_daemon = dermaga\n") ||
		!strings.Contains(filter, "failregex = ^%(__prefix_line)sdermaga: panel login failed from <ADDR>$\n") {
		t.Errorf("HOST-8: dermaga-panel filter:\n%s", filter)
	}
	// HOST-8: only sshd bans escalate to recidive (all ports, SSH included); panel bans never do
	if f2b := s.read("etc/fail2ban/jail.d/90-dermaga.local"); !strings.Contains(f2b, "[recidive]\nenabled = true\nbackend = auto\nfilter = dermaga-recidive\n") {
		t.Errorf("HOST-8: recidive jail must count only sshd bans:\n%s", f2b)
	}
	if filter := s.read("etc/fail2ban/filter.d/dermaga-recidive.conf"); !strings.Contains(filter, "before = recidive.conf\n") ||
		!strings.Contains(filter, `NOTICE\s+\[sshd\]\s+Ban\s+<HOST>\s*$`) {
		t.Errorf("HOST-8: dermaga-recidive filter:\n%s", filter)
	}
	if got := s.read("home/server/.local/bin/dermaga"); got != fakeBinary {
		t.Errorf("INST-9: binary = %q", got)
	}
	if !strings.Contains(s.read("home/server/.ssh/authorized_keys"), testKey) {
		t.Error("INST-5: key not authorised for server")
	}
	if !strings.Contains(calls, "install-settings --ssh-address 192.168.122.217 --ssh-port 4222 --login-key-fingerprint "+testKeyFP) {
		t.Errorf("INST-6: settings not stored:\n%s", calls)
	}
	for _, want := range []string{"ssh -p 4222 server@192.168.122.217", "Keep this window open", "LAPTOP COMMAND FROM dermaga panel", "Lost this? Run `dermaga panel` on the server.", "[OK  ] traefik"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if !strings.Contains(s.read("etc/sudoers.d/90-dermaga-server"), "NOPASSWD") {
		t.Error("HOST-7: SUDO_PASSWORDLESS=yes must write the sudoers rule")
	}
	if !strings.Contains(s.read("etc/sysctl.d/90-dermaga.conf"), "net.ipv4.ip_unprivileged_port_start = 80") {
		t.Error("HOST-6: unprivileged ports for the Traefik sockets")
	}

	// INST-2 / scenario g: running it again changes nothing and reloads nothing.
	out, err = s.run("", s.automated()...)
	if err != nil {
		t.Fatalf("re-run failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "nothing changed: this server was already set up") {
		t.Errorf("re-run output:\n%s", out)
	}
	for _, c := range []string{"systemctl reload", "systemctl restart", "--user restart", "apt-get", "useradd", "daemon-reload", "add-wants", "enable-linger", "passwd server"} {
		if strings.Contains(s.calls(), c) {
			t.Errorf("re-run called %q:\n%s", c, s.calls())
		}
	}
	if len(s.reloads()) != 2 {
		t.Error("re-run reloaded sshd")
	}
}

// UPD-4: running the installer of a newer release hands the verified binary to the installed
// dermaga's update job (keep previous, health check, restore), like the panel's Update.
func TestInstallNewerReleaseUsesUpdateJobUPD4(t *testing.T) {
	newBinary := fakeBin("newer dermaga binary")
	sum := sha256.Sum256([]byte(newBinary))
	digest := hex.EncodeToString(sum[:])
	setup := func(t *testing.T) *fakeServer {
		s := newFakeServer(t)
		s.journal(newLoginOn4222...)
		if out, err := s.run("", s.automated()...); err != nil {
			t.Fatalf("first install: %v\n%s", err, out)
		}
		s.writeStub("downloads/dermaga-linux-amd64", newBinary)
		s.writeStub("downloads/checksums.txt", digest+"  dermaga-linux-amd64\n")
		_ = os.Remove(filepath.Join(s.stub, "calls.log"))
		return s
	}
	target := "home/server/.local/bin/dermaga"

	t.Run("update job", func(t *testing.T) {
		s := setup(t)
		out, err := s.run("", s.automated()...)
		if err != nil {
			t.Fatalf("update failed: %v\n%s", err, out)
		}
		want := "update apply --binary " + filepath.Join(s.root, target) + ".new --sha256 " + digest + " --from v0.10.0-rc.1 --to " + testVersion
		if !strings.Contains(s.calls(), want) {
			t.Fatalf("want %q in calls:\n%s", want, s.calls())
		}
		if got := s.read(target + ".new"); got != newBinary {
			t.Errorf("staged binary = %q", got)
		}
		if got := s.read(target); got != fakeBinary {
			t.Errorf("the installer must leave the swap to the update job, binary = %q", got)
		}
		if strings.Contains(s.calls(), "--user restart dermaga.service") {
			t.Error("the update job restarts dermaga, not the installer")
		}
	})

	t.Run("new version does not start", func(t *testing.T) {
		s := setup(t)
		s.writeStub("update_apply_fails", "")
		out, err := s.run("", s.automated()...)
		if err == nil || !strings.Contains(out, "did not complete") || !strings.Contains(out, "did not answer within 1m0s") {
			t.Fatalf("want a failure naming the job's result:\n%s", out)
		}
	})

	t.Run("installed version without update command", func(t *testing.T) {
		s := setup(t)
		s.writeStub("no_update_command", "")
		out, err := s.run("", s.automated()...)
		if err != nil {
			t.Fatalf("update failed: %v\n%s", err, out)
		}
		if got := s.read(target); got != newBinary {
			t.Errorf("binary = %q, want the new one (replaced by the installer)", got)
		}
		if !strings.Contains(s.calls(), "--user restart dermaga.service") || strings.Contains(s.calls(), "update apply --binary") {
			t.Errorf("want the plain replace and restart:\n%s", s.calls())
		}
	})
}

// LOCK-5 / scenario c and d: without a login on the new port nothing is closed.
func TestInstallTimeoutKeepsOldAccess(t *testing.T) {
	s := newFakeServer(t)
	s.journal(`Accepted publickey for debian from 192.168.122.1 port 51000 ssh2: ED25519 ` + testKeyFP)
	out, err := s.run("", s.automated()...)
	if err == nil {
		t.Fatalf("install must fail without a new login:\n%s", out)
	}
	for _, want := range []string{"Nothing was closed", "Your current way of logging in still works", "Run the same command again"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if d := s.read(dropin); !strings.Contains(d, "Port 22\n") {
		t.Errorf("port 22 must stay open:\n%s", d)
	}
	if nft := s.read("etc/nftables.conf"); !strings.Contains(nft, "tcp dport { 22, 4222 } accept") {
		t.Errorf("firewall must keep port 22:\n%s", nft)
	}
	if len(s.reloads()) != 1 {
		t.Errorf("only the opening reload may happen, got %d", len(s.reloads()))
	}

	// Re-running after the login works resumes and closes the old way in.
	s.journal(newLoginOn4222...)
	if out, err := s.run("", s.automated()...); err != nil {
		t.Fatalf("resume failed: %v\n%s", err, out)
	}
	if strings.Contains(s.read(dropin), "Port 22") {
		t.Error("resumed run must close port 22")
	}
}

// INST-3, INST-5, INST-6, LOCK-3: the interactive path with Enter only, the current login's key
// marked, the private address explained, and "yes" as the manual fallback.
func TestInstallInteractiveEnterOnly(t *testing.T) {
	s := newFakeServer(t)
	s.files["root/.ssh/authorized_keys"] = `no-port-forwarding,command="echo 'Please login as the user \"debian\" rather than the user \"root\".';echo;sleep 10;exit 142" ` + testKey + "\n" +
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK0wmN/Cr3JXqmLW7u+g9pTh+wyqDHpSQEIQczXkVx9q other@laptop\n"
	s.journal(`Accepted publickey for debian from 192.168.122.1 port 51000 ssh2: ED25519 ` + testKeyFP)
	// key (default = the current one), port, address, panel domain, e-mail (skipped), sudo password:
	// no, the panel password twice, plan, then "yes" at the wait
	out, err := s.run("\n\n\npanel.example.com\n\nn\n" + testPassword + "\n" + testPassword + "\n\nyes\n")
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	if !regexp.MustCompile(`1\. ED25519 ` + regexp.QuoteMeta(testKeyFP) + ` laptop \(you logged in with this key\)`).MatchString(out) {
		t.Errorf("INST-5: current key not marked (cloud-init's root key must be deduplicated):\n%s", out)
	}
	for _, want := range []string{"SSH port [4222]", "is private", "Public IP address of this server [192.168.122.217]", "Which key logs in as server? (number, or p to paste another) [1]", "continuing on your word"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(s.read("home/server/.ssh/authorized_keys"), testKey) {
		t.Error("chosen key not authorised")
	}
}

// INST-6: a public IPv4 needs no question.
func TestInstallPublicAddressNotAsked(t *testing.T) {
	s := newFakeServer(t)
	s.env = append(s.env, "TEST_IPV4=203.0.113.10")
	s.journal(newLoginOn4222...)
	out, err := s.run("\n\npanel.example.com\n\n\n" + testPassword + "\n" + testPassword + "\n\nyes\n") // key, port, domain, e-mail, sudo: yes, password twice, plan, yes
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "Public IP address of this server") || !strings.Contains(out, "address 203.0.113.10") {
		t.Errorf("output:\n%s", out)
	}
}

// INST-5 / scenario b: no key on the server; a wrong paste is refused, a valid one accepted.
func TestInstallNoKeyGuidedPaste(t *testing.T) {
	s := newFakeServer(t)
	s.files["home/debian/.ssh/authorized_keys"] = ""
	s.journal(newLoginOn4222...)
	out, err := s.run("not a key\n" + testKey + "\n\n\npanel.example.com\n\nn\n" + testPassword + "\n" + testPassword + "\n\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"No SSH key is set up on this server yet", "ssh-keygen -t ed25519", "never leaves the laptop", "that is not a public key"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// LOCK-1 negative control: a config sshd rejects is rolled back and sshd is never reloaded.
func TestInstallRejectedSSHDConfigRolledBack(t *testing.T) {
	s := newFakeServer(t)
	s.writeStub("sshd_t_fails", "")
	out, err := s.run("", s.automated()...)
	if err == nil || !strings.Contains(out, "sshd rejected the new configuration. The previous one is back") {
		t.Fatalf("expected a refusal:\n%s", out)
	}
	if _, statErr := os.Stat(filepath.Join(s.root, dropin)); statErr == nil {
		t.Error("the rejected drop-in must be removed")
	}
	if strings.Contains(s.calls(), "systemctl reload ssh.service") {
		t.Error("sshd must not be reloaded with a rejected config")
	}
}

// LOCK-1 negative control: when sshd does not listen on the new port after the reload, the
// previous config is restored and sshd reloaded again.
func TestInstallSSHDNotListeningRolledBack(t *testing.T) {
	s := newFakeServer(t)
	s.writeStub("sshd_never_listens_4222", "")
	out, err := s.run("", s.automated()...)
	if err == nil || !strings.Contains(out, "sshd did not listen on port(s) 22 4222") {
		t.Fatalf("expected a rollback:\n%s", out)
	}
	if _, statErr := os.Stat(filepath.Join(s.root, dropin)); statErr == nil {
		t.Error("the drop-in must be removed again")
	}
	if n := strings.Count(s.calls(), "systemctl reload ssh.service"); n != 2 {
		t.Errorf("expected reload, then reload of the restored config; got %d", n)
	}
}

// SEC-22: a binary whose checksum does not match, or is missing, is never installed.
func TestInstallRefusesUnverifiedBinary(t *testing.T) {
	for name, checksums := range map[string]string{
		"mismatch": strings.Repeat("a", 64) + "  dermaga-linux-amd64\n",
		"missing":  strings.Repeat("a", 64) + "  dermaga-linux-arm64\n",
	} {
		t.Run(name, func(t *testing.T) {
			s := newFakeServer(t)
			s.writeStub("downloads/checksums.txt", checksums)
			out, err := s.run("", s.automated()...)
			if err == nil || !strings.Contains(out, "refusing to install") {
				t.Fatalf("expected a refusal:\n%s", out)
			}
			if _, statErr := os.Stat(filepath.Join(s.root, "home/server/.local/bin/dermaga")); statErr == nil {
				t.Error("unverified binary installed")
			}
		})
	}
}

// INST-2, INST-3, INST-7, INST-8: refusals before anything changes.
func TestInstallRefusesBeforeChanging(t *testing.T) {
	cases := map[string]struct {
		prepare func(*fakeServer)
		tty     string
		args    func(*fakeServer) []string
		want    string
	}{
		"not debian 13": {prepare: func(s *fakeServer) { s.files["etc/os-release"] = "ID=debian\nVERSION_ID=\"12\"\n" }, want: "dermaga needs Debian 13 (trixie); this server runs debian 12"},
		"port 80 busy":  {prepare: func(s *fakeServer) { s.writeStub("port80_busy", "") }, want: "another program already uses port 80 or 443"},
		"no terminal":   {prepare: func(s *fakeServer) { s.env = append(s.env, "DERMAGA_TEST_TTY=/nonexistent/tty") }, want: "no terminal to ask questions on"},
		"plan declined": {tty: "\n\n\npanel.example.com\n\nn\n" + testPassword + "\n" + testPassword + "\nn\n", want: "stopped; nothing was changed"},
		"dns wrong": {prepare: func(s *fakeServer) { s.writeStub("dns_wrong", "") }, args: func(s *fakeServer) []string { return s.automated() },
			want: "A  panel.example.com  ->  192.168.122.217"},
		"yes without password file": {args: func(s *fakeServer) []string {
			return []string{"--config", s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes", "PANEL_DOMAIN=panel.example.com"), "--yes"}
		}, want: "PANEL_PASSWORD_FILE"},
		"yes without panel domain": {args: func(s *fakeServer) []string {
			return []string{"--config", s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes", "PANEL_PASSWORD_FILE="+s.passwordFile()), "--yes"}
		}, want: "PANEL_DOMAIN"},
		// an rc.6 server re-running the installer: an app already serves the chosen panel domain
		"panel domain serves an app": {prepare: func(s *fakeServer) { s.writeStub("user_exists", ""); s.writeStub("domain_owner", "shop") },
			args: func(s *fakeServer) []string { return s.automated() }, want: "panel.example.com serves the app shop"},
		"bad acme e-mail": {args: func(s *fakeServer) []string { return s.automated("ACME_EMAIL=not an e-mail") }, want: "is not an e-mail address"},
		"short password file": {args: func(s *fakeServer) []string {
			_ = os.WriteFile(filepath.Join(s.stub, "short"), []byte("short\n"), 0600)
			return []string{"--config", s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes", "PANEL_DOMAIN=panel.example.com", "PANEL_PASSWORD_FILE="+filepath.Join(s.stub, "short")), "--yes"}
		}, want: "at least 12 characters"},
		"yes needs config": {args: func(*fakeServer) []string { return []string{"--yes"} }, want: "--yes needs --config FILE"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newFakeServer(t)
			if tc.prepare != nil {
				tc.prepare(s)
			}
			var args []string
			if tc.args != nil {
				args = tc.args(s)
			}
			out, err := s.run(tc.tty, args...)
			if err == nil || !strings.Contains(out, tc.want) {
				t.Fatalf("expected %q:\n%s", tc.want, out)
			}
			for _, rel := range []string{dropin, "etc/nftables.conf", "etc/sysctl.d/90-dermaga.conf"} {
				if _, statErr := os.Stat(filepath.Join(s.root, rel)); statErr == nil {
					t.Errorf("%s written before the refusal", rel)
				}
			}
			if strings.Contains(s.calls(), "apt-get") {
				t.Error("packages installed before the refusal")
			}
		})
	}
}

// bashFn sources install.sh and runs one function.
func bashFn(t *testing.T, env []string, script string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", "-c", "source ./install.sh; "+script)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// LOCK-3: the login detection on real sshd log lines from dermaga-vm.
func TestLoginSeenOnRealJournal(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	_ = os.MkdirAll(bin, 0755)
	if err := os.WriteFile(filepath.Join(bin, "journalctl"), []byte("#!/bin/sh\ncat testdata/journal_vm_verbose.txt\n"), 0755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
	if out, err := bashFn(t, env, "login_seen 0 4222"); err != nil {
		t.Errorf("login on 4222 not seen: %v %s", err, out)
	}
	// negative controls: another port, or a login with no matching Connection line
	if _, err := bashFn(t, env, "login_seen 0 2222"); err == nil {
		t.Error("a login on 4222 must not count for port 2222")
	}
	if _, err := bashFn(t, env, "SERVER_USER=root; login_seen 0 4222"); err == nil {
		t.Error("a login as server must not count for another user")
	}
}

func TestIsPublicIPv4(t *testing.T) {
	for addr, public := range map[string]bool{
		"203.0.113.10": true, "8.8.8.8": true, "10.0.0.1": false, "172.16.5.4": false, "172.32.0.1": true,
		"192.168.122.217": false, "100.64.0.1": false, "100.128.0.1": true, "127.0.0.1": false, "169.254.1.1": false, "256.1.1.1": false, "-": false,
	} {
		_, err := bashFn(t, nil, "is_public_ipv4 "+addr)
		if (err == nil) != public {
			t.Errorf("is_public_ipv4 %s = %v, want %v", addr, err == nil, public)
		}
	}
}

// sshdEffective runs the real sshd -T on install/testdata/debian13_sshd_config (copied from
// dermaga-vm) with dermaga's drop-in, for one connection context.
func sshdEffective(t *testing.T, dropinContent, context string) map[string]string {
	t.Helper()
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		if _, statErr := os.Stat("/usr/sbin/sshd"); statErr != nil {
			t.Skip("sshd not installed")
		}
		sshd = "/usr/sbin/sshd"
	}
	dir := t.TempDir()
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(dir, "hostkey")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	main, err := os.ReadFile("testdata/debian13_sshd_config")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "d"), 0755)
	cfg := strings.Replace(string(main), "/etc/ssh/sshd_config.d", filepath.Join(dir, "d"), 1)
	// The final drop-in names Debian's host key files (the test key replaces them) and uses
	// DebianBanner, a Debian patch other builds reject; both are checked by sshd -t on dermaga-vm.
	dropinContent = regexp.MustCompile(`(?m)^(HostKey|DebianBanner) .*\n`).ReplaceAllString(dropinContent, "")
	_ = os.WriteFile(filepath.Join(dir, "sshd_config"), []byte(cfg), 0644)
	_ = os.WriteFile(filepath.Join(dir, "d/00-dermaga.conf"), []byte(dropinContent), 0644)
	out, err := exec.Command(sshd, "-T", "-f", filepath.Join(dir, "sshd_config"), "-h", filepath.Join(dir, "hostkey"), "-C", context).CombinedOutput()
	if err != nil {
		t.Fatalf("sshd -T rejected the config: %v\n%s", err, out)
	}
	got := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, " "); ok {
			k = strings.ToLower(k) // OpenSSH 10.6 prints "Port", Debian 13's 10.0 "port"
			if k == "port" {
				got[k] += v + " "
			} else {
				got[k] = v
			}
		}
	}
	return got
}

// LOCK-1 with the real sshd: during the confirmation window port 4222 takes only server with a
// key, and port 22 is unchanged for the provider's user.
func TestSSHDOpenPhaseWithRealSSHD(t *testing.T) {
	open, err := bashFn(t, nil, "render_sshd_open 4222 22")
	if err != nil {
		t.Fatal(err)
	}
	newPort := sshdEffective(t, open, "user=debian,host=x,addr=203.0.113.9,lport=4222")
	if newPort["port"] != "22 4222 " || newPort["allowusers"] != "server" || newPort["authenticationmethods"] != "publickey" || newPort["permitrootlogin"] != "no" {
		t.Errorf("port 4222: %v", newPort)
	}
	oldPort := sshdEffective(t, open, "user=debian,host=x,addr=203.0.113.9,lport=22")
	if oldPort["allowusers"] != "" || oldPort["authenticationmethods"] != "any" {
		t.Errorf("port 22 must be unchanged: allowusers=%q authenticationmethods=%q", oldPort["allowusers"], oldPort["authenticationmethods"])
	}
	if oldPort["x11forwarding"] != "yes" {
		t.Error("Match all must keep sshd_config's own lines global")
	}
	same, _ := bashFn(t, nil, "render_sshd_open 22 22")
	if strings.Contains(same, "Match") {
		t.Errorf("same port: no Match block, or the current login would be restricted:\n%s", same)
	}
}

// TestEffectiveSSHPortsWithRealSSHD checks effective_ssh_ports against real sshd -T when
// render_sshd_open includes Match LocalPort, and verifies a missing port is still reported.
func TestEffectiveSSHPortsWithRealSSHD(t *testing.T) {
	realSSHD, err := exec.LookPath("sshd")
	if err != nil {
		if _, statErr := os.Stat("/usr/sbin/sshd"); statErr != nil {
			t.Skip("sshd not installed")
		}
		realSSHD = "/usr/sbin/sshd"
	}
	dir := t.TempDir()
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(dir, "hostkey")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	main, err := os.ReadFile("testdata/debian13_sshd_config")
	if err != nil {
		t.Fatal(err)
	}
	dropinDir := filepath.Join(dir, "d")
	_ = os.MkdirAll(dropinDir, 0755)
	cfg := strings.Replace(string(main), "/etc/ssh/sshd_config.d", dropinDir, 1)
	cfgPath := filepath.Join(dir, "sshd_config")
	_ = os.WriteFile(cfgPath, []byte(cfg), 0644)

	binDir := filepath.Join(dir, "bin")
	_ = os.MkdirAll(binDir, 0755)
	wrapper := fmt.Sprintf("#!/bin/sh\nexec %s -f %s -h %s \"$@\"\n", realSSHD, cfgPath, filepath.Join(dir, "hostkey"))
	_ = os.WriteFile(filepath.Join(binDir, "sshd"), []byte(wrapper), 0755)

	open, err := bashFn(t, nil, "render_sshd_open 4222 22")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dropinDir, "00-dermaga.conf"), []byte(open), 0644)
	env := []string{"PATH=" + binDir + ":" + os.Getenv("PATH")}
	got, err := bashFn(t, env, "SSH_PORT=4222; effective_ssh_ports")
	if err != nil {
		t.Fatalf("effective_ssh_ports failed: %v (%s)", err, got)
	}
	if strings.TrimSpace(got) != "22\n4222" {
		t.Errorf("effective_ssh_ports = %q, want %q", got, "22\\n4222")
	}

	// Negative control: -C must not hide a missing Port line.
	missingPort := strings.Replace(open, "Port 4222\n", "", 1)
	_ = os.WriteFile(filepath.Join(dropinDir, "00-dermaga.conf"), []byte(missingPort), 0644)
	gotMissing, err := bashFn(t, env, "SSH_PORT=4222; effective_ssh_ports")
	if err != nil {
		t.Fatalf("effective_ssh_ports (missing port) failed: %v (%s)", err, gotMissing)
	}
	if strings.TrimSpace(gotMissing) != "22" {
		t.Errorf("effective_ssh_ports (missing port) = %q, want %q", gotMissing, "22")
	}
}

// HOST-2 with the real sshd: key-only on the chosen port, modern algorithms, AllowUsers server,
// LogLevel VERBOSE, root login off, TCP forwarding local only, no stream-local forwarding.
func TestSSHDFinalWithRealSSHD(t *testing.T) {
	final, err := bashFn(t, nil, "render_sshd_final 4222")
	if err != nil {
		t.Fatal(err)
	}
	got := sshdEffective(t, final, "user=server,host=x,addr=203.0.113.9,lport=4222")
	for k, want := range map[string]string{
		"port": "4222 ", "passwordauthentication": "no", "kbdinteractiveauthentication": "no", "permitrootlogin": "no",
		"authenticationmethods": "publickey", "allowusers": "server", "loglevel": "VERBOSE", "allowtcpforwarding": "local",
		"allowstreamlocalforwarding": "no", "x11forwarding": "no", "permittunnel": "no", "gatewayports": "no",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	for _, k := range []string{"kexalgorithms", "ciphers", "macs"} {
		if got[k] == "" || strings.Contains(got[k], "sha1") || strings.Contains(got[k], "cbc") {
			t.Errorf("%s = %q", k, got[k])
		}
	}
}

func TestInstallScriptSyntax(t *testing.T) {
	if out, err := exec.Command("bash", "-n", "install.sh").CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

// TestInstallFilesWrittenNotAppliedRerun reproduces M3b scenario c: when 00-dermaga.conf and
// /etc/nftables.conf on disk already match the final config (WROTE_CHANGED=0) but live sshd/nft
// still have port 22 open, a rerun must still reload both and fail loudly if port 22 stays open.
func TestInstallFilesWrittenNotAppliedRerun(t *testing.T) {
	setupFinalFiles := func(t *testing.T) *fakeServer {
		t.Helper()
		s := newFakeServer(t)
		s.writeStub("cfg", "SSH_PUBLIC_KEY="+testKey+"\nSSH_PORT=4222\nPUBLIC_ADDRESS=203.0.113.10\nSUDO_PASSWORDLESS=yes\n"+
			"PANEL_DOMAIN=panel.example.com\nPANEL_PASSWORD_FILE="+s.passwordFile()+"\n")
		s.journal(
			"Connection from 192.168.122.1 port 51001 on 192.168.122.217 port 4222 rdomain \"\"",
			"Accepted publickey for server from 192.168.122.1 port 51001 ssh2: ED25519 "+testKeyFP,
		)
		if out, err := s.run("", "--config", filepath.Join(s.stub, "cfg"), "--yes"); err != nil {
			t.Fatalf("initial setup failed: %v\n%s", err, out)
		}
		return s
	}

	t.Run("reloads_when_live_state_stale", func(t *testing.T) {
		s := setupFinalFiles(t)
		staleNFT, err := bashFn(t, nil, "render_nftables 22 4222")
		if err != nil {
			t.Fatal(err)
		}
		s.writeStub("live_ssh_ports", "22\n4222\n")
		s.writeStub("live_nft.conf", staleNFT)
		_ = os.Remove(filepath.Join(s.stub, "calls.log"))

		if out, err := s.run("", "--config", filepath.Join(s.stub, "cfg"), "--yes"); err != nil {
			t.Fatalf("rerun failed: %v\n%s", err, out)
		}
		callsBytes, err := os.ReadFile(filepath.Join(s.stub, "calls.log"))
		if err != nil {
			t.Fatal(err)
		}
		calls := string(callsBytes)
		if !strings.Contains(calls, "systemctl reload ssh.service") {
			t.Fatalf("expected systemctl reload ssh.service when live sshd still listens on 22; calls:\n%s", calls)
		}
		if !strings.Contains(calls, "systemctl reload nftables.service") {
			t.Fatalf("expected systemctl reload nftables.service when live nft still allows 22; calls:\n%s", calls)
		}
	})

	t.Run("fails_loudly_when_sshd_keeps_port_22", func(t *testing.T) {
		s := setupFinalFiles(t)
		s.writeStub("live_ssh_ports", "22\n4222\n")
		s.writeStub("sshd_keeps_stale_ports", "1")
		if out, err := s.run("", "--config", filepath.Join(s.stub, "cfg"), "--yes"); err == nil {
			t.Fatalf("expected rerun to fail loudly when sshd still listens on 22 after reload; output:\n%s", out)
		}
	})

	t.Run("fails_loudly_when_extra_nft_table_accepts_port_22", func(t *testing.T) {
		s := setupFinalFiles(t)
		s.writeStub("extra_nft_table", "table inet extra {\n\tchain input {\n\t\ttcp dport 22 accept\n\t}\n}\n")
		if out, err := s.run("", "--config", filepath.Join(s.stub, "cfg"), "--yes"); err == nil {
			t.Fatalf("expected rerun to fail loudly when another nft table accepts port 22; output:\n%s", out)
		}
	})
}

// vpsFilterTable is the table vps-setup.sh's /etc/nftables.conf declares (M10b spike on dermaga-vm).
const vpsFilterTable = "table inet vps_filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n\t\ttcp dport 4222 accept\n\t\ttcp dport { 80, 443 } accept\n\t}\n}\n"

// Found on dermaga-vm (M10b spike): over vps-setup.sh, the old table stayed loaded next to dermaga's
// after the reload, so the live check failed and the installer stopped. Tables the replaced
// /etc/nftables.conf declared are removed from the live ruleset once dermaga's table is loaded.
func TestInstallRemovesTablesOfTheReplacedFirewallConfig(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	s.files["etc/nftables.conf"] = "#!/usr/sbin/nft -f\n# Managed by vps-setup.sh\ntable inet vps_filter\ndelete table inet vps_filter\n\n" + vpsFilterTable
	s.writeStub("extra_nft_table", vpsFilterTable) // loaded in the kernel
	s.writeStub("active_units", "nftables.service\n")
	out, err := s.run("", s.automated()...)
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	deleted, _ := os.ReadFile(filepath.Join(s.stub, "nft_deleted"))
	if string(deleted) != "delete table inet vps_filter\n" {
		t.Errorf("expected exactly the old table to be deleted, got %q", deleted)
	}
	calls := s.calls()
	if strings.Index(calls, "systemctl reload nftables.service") > strings.Index(calls, "nft delete table inet vps_filter") {
		t.Errorf("the old table must go only after dermaga's table is loaded; calls:\n%s", calls)
	}
	if !strings.Contains(out, "inet vps_filter") {
		t.Errorf("the installer should say which table it removed:\n%s", out)
	}
}

// INST-13, INST-14: the panel domain is checked with the verified binary before any change, and one
// password becomes the sudo password (chpasswd) and the panel admin password (admin set-password),
// both on stdin; the --yes password file is deleted after reading and the password appears nowhere.
func TestInstallPanelDomainAndOnePassword_INST13_INST14(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	args := s.automated("SUDO_PASSWORDLESS=no", "ACME_EMAIL=ops@example.com")
	out, err := s.run("", args...)
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	calls := s.calls()
	check := strings.Index(calls, "dermaga-bin check-domain --domain panel.example.com --address 192.168.122.217")
	if check < 0 || check > strings.Index(calls, "apt-get") {
		t.Fatalf("INST-13: DNS check must run before any change:\n%s", calls)
	}
	if !strings.Contains(calls, "install-settings --ssh-address 192.168.122.217 --ssh-port 4222 --login-key-fingerprint "+testKeyFP+" --panel-domain panel.example.com --acme-email ops@example.com") {
		t.Errorf("panel domain and e-mail not stored:\n%s", calls)
	}
	if got, _ := os.ReadFile(filepath.Join(s.stub, "chpasswd_input")); string(got) != "server:"+testPassword+"\n" {
		t.Errorf("sudo password via chpasswd stdin = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(s.stub, "admin_password")); string(got) != testPassword+"\n" {
		t.Errorf("admin password via set-password stdin = %q", got)
	}
	if strings.Index(calls, "admin set-password") < strings.Index(calls, "start dermaga.service") {
		t.Errorf("the admin password is set once dermaga runs:\n%s", calls)
	}
	if _, err := os.Stat(filepath.Join(s.stub, "panel-password")); !os.IsNotExist(err) {
		t.Error("PANEL_PASSWORD_FILE must be deleted after reading")
	}
	for name, text := range map[string]string{"argv": calls, "output": out} {
		if strings.Contains(text, testPassword) {
			t.Errorf("the password appears in %s", name)
		}
	}
	if strings.Contains(calls, "passwd server") {
		t.Error("passwd must not be used any more (chpasswd on stdin)")
	}

	// Re-run: both passwords exist, none is asked for or set again, and no file is needed.
	_ = os.Remove(filepath.Join(s.stub, "admin_password"))
	_ = os.Remove(filepath.Join(s.stub, "chpasswd_input"))
	out, err = s.run("", "--config", s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217",
		"SUDO_PASSWORDLESS=no", "PANEL_DOMAIN=panel.example.com"), "--yes")
	if err != nil {
		t.Fatalf("re-run: %v\n%s", err, out)
	}
	for _, f := range []string{"admin_password", "chpasswd_input"} {
		if _, err := os.Stat(filepath.Join(s.stub, f)); err == nil {
			t.Errorf("re-run set a password again (%s)", f)
		}
	}
}

// INST-13: --domain answers the question; a re-run keeps the stored domain without asking.
func TestInstallDomainFlagAndRerunKeepsDomain_INST13(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	cfg := s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes",
		"PANEL_PASSWORD_FILE="+s.passwordFile())
	if out, err := s.run("", "--config", cfg, "--yes", "--domain", "Flag.Example.com"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(s.calls(), "--panel-domain flag.example.com") {
		t.Fatalf("--domain not used:\n%s", s.calls())
	}
	// A re-run without the domain (none in the config, no --domain) keeps the stored one.
	out, err := s.run("", "--config", s.config(`SSH_PUBLIC_KEY="`+testKey+`"`, "SSH_PORT=4222", "PUBLIC_ADDRESS=192.168.122.217", "SUDO_PASSWORDLESS=yes"), "--yes")
	if err != nil {
		t.Fatalf("re-run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "panel domain flag.example.com") || !strings.Contains(s.calls(), "check-domain --domain flag.example.com") {
		t.Errorf("re-run must keep and check the stored domain:\n%s\n%s", out, s.calls())
	}
}

// INST-14: typed twice from the terminal, at least 12 characters, asked again until both match.
func TestInstallPasswordPrompt_INST14(t *testing.T) {
	s := newFakeServer(t)
	s.env = append(s.env, "TEST_IPV4=203.0.113.10")
	s.journal(newLoginOn4222...)
	// key, port, domain, e-mail, sudo: no; too short; mismatch; then good twice; plan; yes
	tty := "\n\npanel.example.com\n\nn\nshort\nshort\n" + testPassword + "\nother password 123\n" + testPassword + "\n" + testPassword + "\n\nyes\n"
	out, err := s.run(tty)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"at least 12 characters", "did not match", "separate from the Linux password"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(s.stub, "admin_password")); string(got) != testPassword+"\n" {
		t.Errorf("admin password = %q", got)
	}
	if _, err := os.Stat(filepath.Join(s.stub, "chpasswd_input")); err == nil {
		t.Error("passwordless sudo: chpasswd must not run")
	}
	if strings.Contains(out, testPassword) {
		t.Error("the password was echoed")
	}
}

// DEC-44 for the installer: test-only DNS_RESOLVER and ACME_CA go to the DNS check and to the
// dermaga.service drop-in, with a warning.
func TestInstallTestOnlyResolverAndCA_DEC44(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	out, err := s.run("", s.automated("DNS_RESOLVER=127.0.0.1:8053", "ACME_CA=https://pebble:14000/dir")...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(s.calls(), "check-domain --domain panel.example.com --address 192.168.122.217 --resolver 127.0.0.1:8053") {
		t.Errorf("resolver not used for the check:\n%s", s.calls())
	}
	dropIn := s.read("home/server/.config/systemd/user/dermaga.service.d/90-test-dns.conf")
	for _, want := range []string{"Environment=DERMAGA_DNS_RESOLVER=127.0.0.1:8053", "Environment=DERMAGA_ACME_CA=https://pebble:14000/dir"} {
		if !strings.Contains(dropIn, want) {
			t.Errorf("drop-in lacks %q:\n%s", want, dropIn)
		}
	}
	if !strings.Contains(out, "for testing only") {
		t.Errorf("no warning:\n%s", out)
	}
	// the drop-in folder belongs to server, so server can change or remove the drop-in as doctor says
	// (dermaga-vm, M12b: root owned it and setup_pebble.sh could not replace the file)
	for _, d := range []string{".config", ".config/systemd", ".config/systemd/user", ".config/systemd/user/dermaga.service.d"} {
		if o := s.owner("home/server/" + d); o != "server" {
			t.Errorf("~server/%s belongs to %s, want server", d, o)
		}
	}
}

func TestInstallDisablesLLMNR(t *testing.T) {
	s := newFakeServer(t)
	s.journal(newLoginOn4222...)
	out, err := s.run("", s.automated()...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	dropIn := s.read("etc/systemd/resolved.conf.d/90-dermaga.conf")
	for _, want := range []string{"[Resolve]", "LLMNR=no"} {
		if !strings.Contains(dropIn, want) {
			t.Errorf("resolved drop-in lacks %q:\n%s", want, dropIn)
		}
	}
	// Re-run must be idempotent and keep the same drop-in content.
	out2, err := s.run("", s.automated()...)
	if err != nil {
		t.Fatalf("second run failed: %v\n%s", err, out2)
	}
	if got := s.read("etc/systemd/resolved.conf.d/90-dermaga.conf"); got != dropIn {
		t.Errorf("resolved drop-in changed on rerun:\n%s", got)
	}
}
