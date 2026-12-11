package op

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusMemoryBudget(t *testing.T) {
	const path = "/user.slice/user-1000.slice/user@1000.service/nibfin.slice"
	withSlice := func(p string) string {
		return strings.Replace(twoSlots, `"user":42,`, `"user":42,"cgroupSlice":"nibfin.slice","cgroupPath":"`+p+`",`, 1)
	}
	probe := defaultProbe + "memavailkb 6000000\n"
	cases := []struct {
		name, settings, current, max string
		vm                           bool
		want                         BudgetReport
		code                         string
	}{
		{name: "slice", settings: withSlice(path), current: "2097152\n", max: "8388608\n",
			want: BudgetReport{Kind: BudgetSlice, Slice: "nibfin.slice", UsedKB: 2048, LimitKB: 8192}},
		{name: "dedicated", settings: withSlice(path), current: "2097152\n", max: "max\n",
			want: BudgetReport{Kind: BudgetDedicated, Slice: "nibfin.slice", UsedKB: 2048, LimitKB: 16000000}},
		{name: "not delegated", settings: twoSlots, want: BudgetReport{Kind: BudgetNone, UsedKB: 10000000, LimitKB: 16000000}},
		{name: "machine", settings: withSlice(path), vm: true, want: BudgetReport{Kind: BudgetMachine, UsedKB: 10000000, LimitKB: 16000000}},
		{name: "unreadable files", settings: withSlice(path), code: CodePodmanFailed},
		{name: "unreadable limit", settings: withSlice(path), current: "1\n", code: CodePodmanFailed},
		{name: "relative path", settings: withSlice("nibfin.slice"), code: CodeInvalidArgument},
		{name: "path that climbs", settings: withSlice("/user.slice/../etc"), code: CodeInvalidArgument},
		{name: "path with a space", settings: withSlice("/a b"), code: CodeInvalidArgument},
		{name: "unreadable settings", settings: "{", code: CodeInvalidArgument},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := newNFFake(t, &fakeHost{probe: probe, vm: c.vm})
			n.installed(t, c.settings, nfImage)
			n.put(filepath.Join(n.stub, "status"), busyStatus)
			if c.current != "" {
				n.put(filepath.Join(cgroupRoot+path, "memory.current"), c.current)
			}
			if c.max != "" {
				n.put(filepath.Join(cgroupRoot+path, "memory.max"), c.max)
			}
			b := ProbeNibfinHost(context.Background(), nfUser).Report(context.Background()).Memory.Budget
			if b == nil {
				t.Fatal("no budget")
			}
			if c.code != "" {
				if Code(b.Error) != c.code || b.UsedKB != 0 || b.LimitKB != 0 {
					t.Errorf("budget = %+v %v", b, b.Error)
				}
				return
			}
			if *b != c.want {
				t.Errorf("budget = %+v %v, want %+v", b, b.Error, c.want)
			}
		})
	}
}
