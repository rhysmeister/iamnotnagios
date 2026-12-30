package register

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iann/iann/internal/config"
)

// Output of discoverWindowsScript on Windows Server 2022 in Hyper-V.
const sampleWindows = "@@hostname\r\nWIN-SRV01\r\n@@os\r\nMicrosoft Windows Server 2022 Standard\r\n@@version\r\n10.0.20348\r\n@@arch\r\n64-bit\r\n" +
	"@@cpus\r\n4\r\n@@mem\r\n8589398016\r\n@@model\r\nMicrosoft Corporation Virtual Machine\r\n@@admin\r\nTrue\r\n@@user\r\nLAB\\monitor\r\n@@listen\r\n" +
	"0.0.0.0 135 svchost\r\n:: 135 svchost\r\n0.0.0.0 445 System\r\n0.0.0.0 5985 System\r\n127.0.0.1 8081 adminsvc\r\nfe80::1%12 3389 svchost\r\n0.0.0.0 49664 lsass\r\n@@end\r\n"

func TestParseWindowsFacts(t *testing.T) {
	f := ParseWindowsFacts(sampleWindows)
	if f.Hostname != "win-srv01" || f.OS != "Windows Server 2022 Standard" || f.OSID != "windows" || f.Kernel != "Windows NT 10.0.20348" ||
		f.CPUs != 4 || f.MemoryBytes != 8589398016 || f.Virt != "microsoft" || !f.Sudo || f.User != `LAB\monitor` || f.Arch != "64-bit" {
		t.Fatalf("facts: %+v", f)
	}
	byPort := map[int]Listener{}
	for _, l := range f.Listeners {
		byPort[l.Port] = l
	}
	if len(byPort) != 6 || strings.Join(byPort[135].Addresses, ",") != "0.0.0.0,::" || byPort[135].Process != "svchost" ||
		!byPort[8081].LocalOnly || byPort[3389].Addresses[0] != "fe80::1" {
		t.Fatalf("listeners: %+v", f.Listeners)
	}

	ports := make([]Port, 0, len(f.Listeners))
	for _, l := range f.Listeners {
		p := Port{Listener: l, Reachable: !l.LocalOnly, Protocol: "tcp"}
		if l.Port == 5985 {
			p.Protocol = "http"
		}
		ports = append(ports, p)
	}
	SuggestWindows(ports, []string{"cpu"})
	got := map[int]Port{}
	for _, p := range ports {
		got[p.Port] = p
	}
	if p := got[8081]; p.Kind == KindProcs || p.Selected {
		t.Errorf("a loopback port on Windows must not become a process check: %+v", p)
	}
	if p := got[49664]; p.Selected || !strings.Contains(p.Note, "dynamic") {
		t.Errorf("dynamic RPC port: %+v", p)
	}
	if p := got[5985]; p.Service != "winrm" || p.Kind != KindHTTP || !p.Selected {
		t.Errorf("winrm port: %+v", p)
	}
	if p := got[445]; p.Service != "smb" || !p.Selected {
		t.Errorf("smb port: %+v", p)
	}
}

func TestForTarget(t *testing.T) {
	k := &Conn{Type: ConnKubectl, Kubectl: &KubectlEntry{Namespace: "apps", Container: "app"}}
	c, addr, err := k.ForTarget("monitoring/prom-0")
	if err != nil || addr != "prom-0" || c.Kubectl.Namespace != "monitoring" || c.Kubectl.Pod != "prom-0" || c.Kubectl.Container != "app" || k.Kubectl.Pod != "" {
		t.Fatalf("kubectl: %+v %q %v", c, addr, err)
	}
	w := &Conn{Type: ConnWinRM, WinRM: &WinRMEntry{User: "monitor", PasswordEnv: "P"}}
	if c, addr, err := w.ForTarget("[fd00::5]:5986"); err != nil || addr != "fd00::5" || c.WinRM.Port != 5986 {
		t.Fatalf("winrm: %+v %q %v", c, addr, err)
	}
	if _, _, err := (&Conn{Type: ConnDocker}).ForTarget("bad name"); err == nil {
		t.Error("a container name with a space must be refused")
	}
	if _, _, err := (&Conn{Type: ConnKubectl}).ForTarget("Web_0"); err == nil {
		t.Error("an invalid pod name must be refused")
	}
}

// What the wizard writes for each connection type loads, and means that
// connection.
func TestDocConnections(t *testing.T) {
	d := &Doc{}
	hosts := []Host{
		{Name: "web01", Address: "web01", Profiles: []string{"linux"}, Conn: &Conn{Type: ConnDocker, Docker: &DockerEntry{Container: "lab-web01-1", User: "iann"}}},
		{Name: "prom-0", Address: "10.42.0.7", Profiles: []string{"linux"}, Conn: &Conn{Type: ConnKubectl, Kubectl: &KubectlEntry{Pod: "prom-0", Namespace: "monitoring"}}},
		{Name: "win01", Address: "10.0.0.50", Profiles: []string{"windows"}, Exclude: []string{"uptime"}, Conn: &Conn{Type: ConnWinRM, WinRM: &WinRMEntry{User: `LAB\monitor`, PasswordEnv: "IANN_WINRM_PASSWORD"}},
			Services: []PortService{{Name: "rdp", Kind: KindTCP, Port: 3389}}},
	}
	for _, h := range hosts {
		if err := d.Put(h); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := d.Bytes()
	dir := t.TempDir()
	main, file := filepath.Join(dir, "iann.yaml"), filepath.Join(dir, "hosts.yaml")
	_ = os.WriteFile(main, []byte("ssh: { user: iann }\n"), 0o644)
	_ = os.WriteFile(file, b, 0o644)
	t.Setenv("IANN_WINRM_PASSWORD", "x")
	cfg, files, probs := config.LoadWith(main, file)
	m := config.Resolve(cfg, files)
	if probs = append(probs, m.Problems...); probs.HasErrors() {
		t.Fatalf("errors: %v\n%s", probs, b)
	}
	if strings.Contains(string(b), "ssh:") {
		t.Errorf("no host here uses SSH:\n%s", b)
	}
	for name, want := range map[string]string{"web01": "docker://iann@lab-web01-1", "prom-0": "kubectl://monitoring/prom-0", "win01": `winrm://LAB\monitor@10.0.0.50:5985`} {
		if c := m.HostConn[name]; c == nil || c.String() != want {
			t.Errorf("%s: %v, want %s", name, c, want)
		}
	}
	if m.ObjByKey["win01/cpu"] == nil || m.ObjByKey["win01/uptime"] != nil || m.ObjByKey["win01/rdp"] == nil {
		t.Errorf("win01 checks wrong:\n%s", b)
	}

	if err := d.Put(Host{Name: "win02", Address: "x", Conn: &Conn{Type: ConnWinRM, WinRM: &WinRMEntry{User: "u", PasswordEnv: "P"}},
		Services: []PortService{{Name: "a", Kind: KindProcs, Port: 1, Process: "a"}}}); err == nil {
		t.Error("a process check on Windows must be refused")
	}
}
