//go:build linux

package security

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestManagedPolicyHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.local")
	if data, err := readManagedConfig(path); err != nil || data != nil {
		t.Fatal("missing config", data, err)
	}
	for _, ssh := range []bool{false, true} {
		want := JailPolicy{SSH: ssh, Enabled: true, Port: 22, Find: 300, Retry: 5}
		data, err := renderJail(want)
		if err != nil {
			t.Fatal(err)
		}
		data = strings.Replace(data, owner, owner+"# local comment\n\n", 1)
		data = strings.Replace(data, "enabled = true", "enabled=true", 1)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, owned := managedPolicy(path); !owned || got != want {
			t.Fatalf("got %+v, owned=%t", got, owned)
		}
	}
	if err := os.WriteFile(path, []byte(marker+"\n[sshd]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, owned := managedPolicy(path); !owned {
		t.Fatal("missing metadata must not prevent overwriting a marked file")
	}
	if err := os.WriteFile(path, []byte("[sshd]\n"+owner), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readManagedConfig(path); err == nil {
		t.Fatal("accepted file without ownership header")
	}
}

func TestJailBanDuration(t *testing.T) {
	for _, ssh := range []bool{false, true} {
		for _, tc := range []struct{ seconds, native int }{{0, -1}, {1, 1}, {59, 59}, {3600, 3600}} {
			p := JailPolicy{SSH: ssh, Enabled: true, Port: 22, Retry: 5, Find: 300, Ban: tc.seconds}
			data, err := renderJail(p)
			if err != nil || !strings.Contains(data, fmt.Sprintf("\nbantime = %d\n", tc.native)) ||
				!strings.Contains(data, fmt.Sprintf(`"ban":%d,`, tc.seconds)) {
				t.Fatalf("ssh=%t, ban=%d: %v\n%s", ssh, tc.seconds, err, data)
			}
		}
	}
	if _, err := renderJail(JailPolicy{Port: 22, Retry: 5, Find: 300, Ban: -1}); err == nil {
		t.Fatal("negative duration accepted from panel")
	}
}

func TestFail2BanFilter(t *testing.T) {
	binary, err := exec.LookPath("fail2ban-regex")
	if err != nil {
		t.Skip("fail2ban-regex not installed")
	}
	filter := filepath.Join(t.TempDir(), "mo-server-panel.conf")
	if err := os.WriteFile(filter, []byte(filterData), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(binary, "[auth] panel login failure remote_ip=192.0.2.31", filter).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "1 matched") {
		t.Fatalf("filter: %v %s", err, out)
	}
}

func TestFail2BanJailIsolation(t *testing.T) {
	names := parseJails("Status\n`- Jail list:\tsshd, mo-server-panel\n")
	if !reflect.DeepEqual(names, []string{"sshd", "mo-server-panel"}) {
		t.Fatal(names)
	}
	if got := parseFail2BanIPs("`- Banned IP list:\t"); got == nil || len(got) != 0 {
		t.Fatal("empty list must encode as []")
	}
	policy := JailPolicy{Enabled: true, Find: 300, Ban: 3600, Retry: 5, Port: 8900, Ignore: "192.0.2.11/24, ::1"}
	data, err := renderJail(policy)
	if err != nil || strings.Contains(data, "[sshd]") || !strings.Contains(data, "192.0.2.0/24") || !strings.Contains(data, "port = 8900") {
		t.Fatal(data, err)
	}
	policy.Ignore = "bad\n[other]"
	if _, err = renderJail(policy); err == nil {
		t.Fatal("invalid whitelist accepted")
	}
}

func TestParseFail2BanIPs(t *testing.T) {
	output := "Status for the jail: sshd\n|- Banned IP list: 192.0.2.10 2001:db8::2 192.0.2.10\n"
	want := []string{"192.0.2.10", "2001:db8::2"}
	if got := parseFail2BanIPs(output); !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed IPs = %#v, want %#v", got, want)
	}
}
