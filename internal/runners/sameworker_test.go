package runners

import "testing"

func TestSameWorkerProductionOrigins(t *testing.T) {
	const old, cur, staging = "https://nibfin-worker.tabacotaco.workers.dev", "https://mcp.nibfin.com", "https://nibfin-worker-staging.tabacotaco.workers.dev"
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{old, cur, true}, {cur, old, true}, {old, old, true}, {cur, cur, true},
		{old + "/", cur, true}, {cur, old + ":443", true}, {"HTTPS://MCP.NIBFIN.COM/", old, true},
		{staging, cur, false}, {old, staging, false}, {staging, staging, true},
		{"https://nibfin-7.octo.workers.dev", cur, false}, {old, "https://nibfin-7.octo.workers.dev", false},
	} {
		if got := SameWorker(c.a, c.b); got != c.want {
			t.Errorf("SameWorker(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestAddConnectionRefusesOneInstallationUnderBothProductionURLs(t *testing.T) {
	s, err := ParseSettings([]byte(`{"worker":"https://nibfin-worker.tabacotaco.workers.dev","installation":10,"user":42}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddConnection(Connection{ID: "a", Kind: KindOwn, Worker: "https://mcp.nibfin.com", Installation: 10, User: 42}); err == nil {
		t.Error("the default's installation was added again under the new URL")
	}
	if err := s.AddConnection(Connection{ID: "b", Kind: KindOwn, Worker: "https://nibfin-worker.tabacotaco.workers.dev", Installation: 11, User: 42}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddConnection(Connection{ID: "c", Kind: KindOwn, Worker: "https://mcp.nibfin.com", Installation: 11, User: 42}); err == nil {
		t.Error("a named installation was added again under the new URL")
	}
}
