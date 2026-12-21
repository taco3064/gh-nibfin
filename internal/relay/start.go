package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// markStarted writes <id>.started.json, which tells nibfin-host that the
// station picked the command up and since when. A file that is already there
// stays, so a command that was interrupted and runs again keeps its first
// time. The report is extra: when it cannot be written, the cause is logged
// and the command runs all the same.
func (r *Relay) markStarted(id string) {
	name := id + ".started.json"
	_, err := os.Lstat(filepath.Join(r.commands(), name))
	if err == nil {
		return
	}
	if errors.Is(err, fs.ErrNotExist) {
		b, _ := json.Marshal(map[string]string{"started_at": r.Now().UTC().Format(time.RFC3339Nano)})
		err = r.place(name, b)
	}
	if err != nil {
		fmt.Fprintf(r.Log, "relay: cannot write the start file of command %s: %v\n", id, err)
	}
}
