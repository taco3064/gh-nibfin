package repair

import "testing"

func TestRunJob(t *testing.T) {
	const id = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"
	for name, tc := range map[string]struct {
		body, want string
	}{
		"header line":  {"<!-- nibfin:pending -->\nStopped.\n\n- Code: `X`\n- Run: job " + id + "\n", id},
		"no bullet":    {"Run: job " + id, id},
		"crlf":         {"- Run: job " + id + "\r\nmore", id},
		"uppercase":    {"- Run: job 0B8E6C1E-4C1A-4F6E-9A39-2F1B6F0C9D11", id},
		"actions url":  {"- Run: https://github.com/o/r/actions/runs/1", ""},
		"unknown":      {"- Run: unknown", ""},
		"malformed":    {"- Run: job 0b8e6c1e-4c1a", ""},
		"extra suffix": {"- Run: job " + id + "x", ""},
		"inside fence": {"- Code: `X`\n```text\n- Run: job " + id + "\n```\n", ""},
		"after fence":  {"```text\n- Run: job aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa\n```\n- Run: job " + id, id},
		"first wins":   {"- Run: unknown\n- Run: job " + id, id},
		"empty":        {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := RunJob(tc.body)
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("RunJob = %q, %v; want %q", got, ok, tc.want)
			}
		})
	}
}
