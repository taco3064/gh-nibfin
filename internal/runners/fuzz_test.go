package runners

import (
	"sort"
	"testing"
)

func FuzzParseSettings(f *testing.F) {
	for _, s := range []string{
		sampleSettings,
		`{"providers":{"claude":{"slots":2},"codex":{"slots":1}},"user":1}`,
		`{"worker":"w","unknown":{"a":[1,2,{"b":null}]}}`,
		`{"providers":[]}`, `{"providers":null}`, `{"slots":"2"}`,
		`{"providers":{"claude":{"slots":1}},}`,
		`null`, `[]`, ``, `not json`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		s, err := ParseSettings(raw)
		if err != nil {
			if s != nil {
				t.Fatal("settings and an error")
			}
			return
		}
		if s == nil {
			t.Fatal("no settings and no error")
		}
		s.VerificationSlots()
		s.ProviderNames()
		s.Count()
		for _, p := range s.Providers {
			p.Model()
		}
	})
}

func FuzzParseHosts(f *testing.F) {
	dirs := "dirs " + b64("/d") + " " + b64("/q") + " " + b64("/run/user/1") + " 1 active\n"
	for _, s := range []string{
		dirs + "host 9 - 0 - inactive " + b64("") + "\n" +
			"host 7 b64:" + b64(sampleSettings) + " 1 b64:" + b64("[Unit]\n") + " active " + b64("img@sha256:1\n") + "\n" +
			"host 8 b64:" + b64("{bad") + " 0 - failed " + b64("") + "\n",
		"host 7 - 0 - x " + b64(""),
		dirs + dirs,
		dirs + "host 7 - 0 b64:!! x " + b64(""),
		"dirs " + b64("rel") + " " + b64("/q") + " " + b64("/r") + " 1 active",
		dirs + "host 7-p - 0 - x " + b64(""),
		dirs + "x-y",
		dirs + "host 7 -",
		"", " ", dirs + "host " + string(make([]byte, 5000)),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, out string) {
		inv, err := ParseHosts(out)
		if err != nil {
			if inv != nil {
				t.Fatal("inventory and an error")
			}
			return
		}
		if inv == nil {
			t.Fatal("no inventory and no error")
		}
		if !sort.SliceIsSorted(inv.Hosts, func(i, j int) bool {
			a, b := inv.Hosts[i], inv.Hosts[j]
			return a.User < b.User || a.User == b.User && a.Profile < b.Profile
		}) {
			t.Fatalf("hosts not sorted: %+v", inv.Hosts)
		}
	})
}

func FuzzDecodeStatus(f *testing.F) {
	for _, s := range []string{
		`{"name":"box","user":42,"worker":{"state":"connected","since":"t"},"slots":{"claude":{"total":2,"busy":1}},` +
			`"shared":{"total":3,"busy":1},"providers":{"claude":{"busy":1}},"verification":{"total":1,"busy":0},` +
			`"jobs":[{"id":"a","repo":"o/r","issue":7,"state":"running"}],"updatedAt":"u",` +
			`"connections":[{"id":"c1","worker":{"state":"connected"}}]}`,
		`{"jobs":[{"id":"b","issue":"seven","state":"held"},"not an object",{"sha":null}]}`,
		`{"slots":null}`, `{"slots":{"claude":null}}`, `{"jobs":{}}`,
		`not json`, `[]`, ``,
	} {
		f.Add([]byte(s))
	}
	settings, err := ParseSettings([]byte(sampleSettings))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		s, err := DecodeStatus(raw)
		if err != nil {
			return
		}
		s.Running("")
		s.BusyOf("claude")
		s.Connection("c1")
		s.TotalsMatch(settings)
	})
}
