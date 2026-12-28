package image

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
)

// This file lets a machine without a gh login verify the image: gh refuses to
// look attestations up without one, but verifies a file of attestations
// without it, and SourceRepo's attestations are public.

// apiBase is GitHub's API; tests replace it.
var apiBase = "https://api.github.com"

// maxAttestations bounds the public answer that is read.
const maxAttestations = 16 << 20

// publicBundle writes the public attestations of ref's digest, one bundle per
// line, to a temporary file and returns its path, which the caller removes.
// No credential is sent.
func publicBundle(ctx context.Context, ref string) (string, error) {
	_, digest, _ := strings.Cut(ref, "@")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/repos/"+SourceRepo+"/attestations/"+digest, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 30 * time.Second, Transport: ghretry.Transport(nil)}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("read the public attestations: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read the public attestations: GitHub returned %s", resp.Status)
	}
	var answer struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAttestations)).Decode(&answer); err != nil {
		return "", fmt.Errorf("read the public attestations: %w", err)
	}
	var lines bytes.Buffer
	for _, a := range answer.Attestations {
		if len(a.Bundle) == 0 || string(a.Bundle) == "null" {
			continue
		}
		if err := json.Compact(&lines, a.Bundle); err != nil {
			return "", fmt.Errorf("read the public attestations: %w", err)
		}
		lines.WriteByte('\n')
	}
	if lines.Len() == 0 {
		return "", errors.New("read the public attestations: GitHub returned none with a bundle")
	}
	f, err := os.CreateTemp("", "nibfin-attestation-*.jsonl")
	if err != nil {
		return "", err
	}
	_, err = f.Write(lines.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
