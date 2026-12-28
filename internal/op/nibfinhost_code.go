package op

import (
	"context"
	"strconv"
)

// codeAdd is station add <provider> --code: it makes sure the provider is on
// the station (hostAdd, installing the station first when there is none) and
// then connects the station to the code's installation (hostConnect). It only
// orders the two operations; each keeps its own items and read-back.
type codeAdd struct {
	add  *hostAdd
	conn *hostConnect

	// What Plan returned for each part. connPlan is empty while the
	// connection can only be planned once the add has run.
	addPlan  Plan
	connPlan Plan
	// added is true once the add's changes are applied, connected once the
	// connection is planned after it.
	added     bool
	connected bool
}

// Plan only reads.
func (c *codeAdd) Plan(ctx context.Context) (Plan, error) {
	// The code is checked before anything is read or confirmed.
	code, err := parseCode(c.conn.p.Code)
	if err != nil {
		return Plan{Operation: "station add", Steps: []Step{}, Confirm: true}, err
	}
	plan, err := c.add.Plan(ctx)
	if err != nil {
		return plan, err
	}
	c.addPlan, c.connPlan = plan, Plan{}
	if !c.stationReady() {
		// There is no unit or settings.json to plan the connection from.
		item := Step{ID: idConnection, Action: "add connection", Target: "installation " + strconv.FormatInt(code.installation, 10),
			Detail: "registered by the code after the station is installed", Next: "present", AfterStart: true}
		plan.Steps = append(append([]Step{}, plan.Steps...), item)
		Checked(ctx, item)
		return plan, nil
	}
	// The items are reported once they are merged with the add's.
	cp, err := c.conn.Plan(withoutChecked(ctx))
	if err != nil {
		return plan, err
	}
	c.connPlan = cp
	steps := append([]Step{}, plan.Steps...)
	var fresh []Step
	for _, s := range cp.Steps {
		i := stepIndex(steps, s.ID)
		switch {
		case i < 0:
		case steps[i].NoChange && !s.NoChange:
			steps = append(steps[:i], steps[i+1:]...)
		default:
			continue
		}
		steps = append(steps, s)
		fresh = append(fresh, s)
	}
	Checked(ctx, fresh...)
	plan.Steps = steps
	plan.Notes = append(append([]string{}, plan.Notes...), cp.Notes...)
	return plan, nil
}

// stationReady reports whether the station is installed as the connection
// needs it: its machine runs, and it has a unit and a named settings.json for
// the shared Worker.
func (c *codeAdd) stationReady() bool {
	a := c.add
	if a.stopped || a.n == nil || a.cur == nil || a.cur.Name == "" || a.migrate {
		return false
	}
	in, _ := a.n.inst()
	return in.HasUnit
}

func stepIndex(steps []Step, id string) int {
	for i, s := range steps {
		if s.ID == id {
			return i
		}
	}
	return -1
}

// Apply runs the add, then plans the connection from the station as it now is
// and applies that.
func (c *codeAdd) Apply(ctx context.Context, _ Plan) error {
	c.added, c.connected = false, false
	if len(Appliable(c.addPlan.Steps)) > 0 {
		if err := c.add.Apply(ctx, c.addPlan); err != nil {
			return err
		}
	}
	c.added = true
	cp, err := c.conn.Plan(ctx)
	if err != nil {
		return err
	}
	c.connPlan, c.connected = cp, true
	if err := c.conn.Apply(ctx, cp); err != nil {
		return err
	}
	// The connection may have put the station into the boot targets, so the
	// add's read-back expects that unit.
	if c.conn.unit != "" {
		c.add.unit = c.conn.unit
	}
	return nil
}

// ReadBackAfterApplyError reads back what the add applied when the connection
// was refused or failed after it.
func (c *codeAdd) ReadBackAfterApplyError() bool { return c.added }

// ReadBack reads back both parts; the connection only once it was planned.
// The items and notes of both are reported, and the add's error comes first.
func (c *codeAdd) ReadBack(ctx context.Context, _ Plan) (Result, error) {
	r, err := c.add.ReadBack(ctx, c.addPlan)
	// The login a run told never to prompt left to the person is what it
	// ends with only when nothing else failed.
	var needed error
	if Code(err) == CodeLoginNeeded {
		needed, err = err, nil
	}
	// Without an Apply, the connection's plan is the one Plan made.
	if !c.connected && c.added || c.connPlan.Steps == nil {
		if err == nil {
			err = needed
		}
		return r, err
	}
	cr, cerr := c.conn.ReadBack(ctx, c.connPlan)
	if err == nil {
		err = cerr
	}
	if err == nil {
		err = needed
	}
	return mergeResults(r, cr), err
}

// mergeResults joins two read-backs; an item of both is the later one's.
func mergeResults(a, b Result) Result {
	if a == nil {
		return b
	}
	items, _ := a[ResultItems].([]Check)
	more, _ := b[ResultItems].([]Check)
	items = append([]Check{}, items...)
	for _, x := range more {
		found := false
		for i := range items {
			if items[i].ID == x.ID {
				items[i], found = x, true
			}
		}
		if !found {
			items = append(items, x)
		}
	}
	notes, _ := a[ResultNotes].([]string)
	extra, _ := b[ResultNotes].([]string)
	for k, v := range b {
		a[k] = v
	}
	a[ResultItems], a[ResultNotes] = items, append(append([]string{}, notes...), extra...)
	return a
}
