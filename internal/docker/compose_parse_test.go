package docker

import (
	"strings"
	"testing"
)

func TestComposeName(t *testing.T) {
	for _, name := range []string{"web", "1-a_b", strings.Repeat("x", 63)} {
		if err := ValidateComposeName(name); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"", ".", "..", "a.b", "a/b", `a\b`, "-x", "_x", "A", "a\n", strings.Repeat("a", 64)} {
		if ValidateComposeName(name) == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestComposeLSAndMerge(t *testing.T) {
	a := `{"Name":"web","Status":"running(2), exited(1)","ConfigFiles":"/opt/1panel/apps/web/compose.yml, /opt/1panel/apps/web/override.yaml"}`
	b := `{"Name":"db","Status":"running(1)","ConfigFiles":["/opt/moserverpanel/apps/db/compose.yaml"]}`
	for _, data := range []string{"[" + a + "," + b + "]", a + "\n" + b + "\n"} {
		items, err := ParseComposeLS([]byte(data))
		if err != nil || len(items) != 2 {
			t.Fatal(items, err)
		}
		p := items[0]
		if p.Managed || p.Running != 2 || p.Total != 3 || p.WorkDir != "/opt/1panel/apps/web" || len(p.ConfigFiles) != 2 || !items[1].Managed {
			t.Fatal(items)
		}
		merged := MergeComposeProjects(items, []ComposeProject{{Name: "db", Managed: true}, {Name: "web", Managed: true}, {Name: "idle", Managed: true, Status: "down"}})
		if len(merged) != 3 || merged[0].Running != 1 || merged[1].Status != "down" || merged[2].Managed {
			t.Fatal(merged)
		}
	}
	if _, err := ParseComposeLS([]byte("bad")); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}
