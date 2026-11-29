package steps

import (
	"image"
	"slices"
	"time"
)

// After the recording its steps can be edited: a description changed, the
// time that a step is shown, a step deleted, a part of the screenshots
// masked. Every edit can be taken
// back and done again, as often as there were edits.
//
// An edit never changes a step or a box where it is. It puts a changed copy
// in a new list, so the lists of before stay as they were and to undo is to
// take the lists of before. A copy of a step shares its screenshot with the
// step it was made of, so a list costs little.

// Box is a part of the screen that is blacked out in the screenshots: one
// rectangle that is on every step from the one it was drawn on, until the
// step it was removed on. What is not for others to see is mostly in the
// same place for many steps in a row.
//
// The rectangle is a place on the screen, not in a screenshot: screenshots
// can be of different screens or windows, and the box is on each where that
// place is in it.
type Box struct {
	ID    int
	Rect  image.Rectangle // on the screen
	From  int             // the ID of the step it was drawn on
	Until int             // the ID of the step it was removed on; 0: it is on all steps from From on
}

// Placed is a box as it is on the screenshot of one step.
type Placed struct {
	ID   int
	Rect image.Rectangle // in the pixels of the screenshot
}

// in returns where the box is in the screenshot of a step, in its pixels.
// It is empty when the box is not on the step, or not in what the
// screenshot shows.
func (b Box) in(s *Step) image.Rectangle {
	if s.Image == nil || s.ID < b.From || b.Until != 0 && s.ID >= b.Until {
		return image.Rectangle{}
	}
	return b.Rect.Sub(s.Origin).Intersect(image.Rect(0, 0, s.Width, s.Height))
}

// withBoxes returns a copy of a step with the boxes that are on it.
func (r *Recording) withBoxes(s *Step) Step {
	c := *s
	c.Boxes = nil
	for _, b := range r.boxes {
		if rc := b.in(s); !rc.Empty() {
			c.Boxes = append(c.Boxes, rc)
		}
	}
	return c
}

// version is what an edit can change, before or after the edit.
type version struct {
	steps []*Step
	boxes []Box
	at    int // the step that the edit was about
}

// commit makes the lists the steps and the boxes, as an edit about step at.
func (r *Recording) commit(steps []*Step, boxes []Box, at int) {
	r.undo = append(r.undo, version{r.steps, r.boxes, at})
	r.redo = nil
	r.steps, r.boxes = steps, boxes
}

// SetText gives step i the text that the user wrote.
func (r *Recording) SetText(i int, text string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) || r.steps[i].Text == text {
		return false
	}
	s := *r.steps[i]
	s.Text, s.Edited = text, true
	list := slices.Clone(r.steps)
	list[i] = &s
	r.commit(list, r.boxes, i)
	return true
}

// SetShown sets how long step i is shown in the video, which is as long as
// the step took until it is set. A time that is not between MinShown and
// MaxShown, or that is the time already, changes nothing.
func (r *Recording) SetShown(i int, d time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	d = d.Truncate(time.Millisecond)
	if i < 0 || i >= len(r.steps) || d < MinShown || d > MaxShown || d == shown(r.steps, i, r.length()) {
		return false
	}
	s := *r.steps[i]
	s.Shown = d
	list := slices.Clone(r.steps)
	list[i] = &s
	r.commit(list, r.boxes, i)
	return true
}

// Delete removes step i. The boxes stay as they are: one that was drawn or
// removed on this step is from the next step on.
func (r *Recording) Delete(i int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return false
	}
	r.commit(slices.Delete(slices.Clone(r.steps), i, i+1), r.boxes, i)
	return true
}

// BoxesAt returns the boxes that are on the screenshot of step i, the one
// that was drawn last at the end.
func (r *Recording) BoxesAt(i int) []Placed {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return nil
	}
	var out []Placed
	for _, b := range r.boxes {
		if rc := b.in(r.steps[i]); !rc.Empty() {
			out = append(out, Placed{b.ID, rc})
		}
	}
	return out
}

// AddBox blacks out a part of the screenshot of step i, given in the pixels
// of that screenshot, and the same place on the screen in the screenshots
// of all steps after it. What is outside the screenshot is cut off. It
// returns the ID of the box, or 0 when there is nothing to black out.
func (r *Recording) AddBox(i int, box image.Rectangle) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return 0
	}
	s := r.steps[i]
	box = box.Intersect(image.Rect(0, 0, s.Width, s.Height))
	if s.Image == nil || box.Empty() {
		return 0
	}
	r.ids++
	r.commit(r.steps, append(slices.Clone(r.boxes), Box{ID: r.ids, Rect: box.Add(s.Origin), From: s.ID}), i)
	return r.ids
}

// first returns the first step that has a box on its screenshot, or -1.
func (r *Recording) first(b Box) int {
	for i, s := range r.steps {
		if !b.in(s).Empty() {
			return i
		}
	}
	return -1
}

// FirstStep returns the first step that has the box on its screenshot.
func (r *Recording) FirstStep(id int) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.boxes {
		if b.ID == id {
			i := r.first(b)
			return i, i >= 0
		}
	}
	return 0, false
}

// removed returns the boxes without box k from step i on: the box ends at
// that step, or is gone when that is where it begins.
func (r *Recording) removed(boxes []Box, k, i int) []Box {
	if first := r.first(boxes[k]); first < 0 || i <= first {
		return slices.Delete(boxes, k, k+1)
	}
	boxes[k].Until = r.steps[i].ID
	return boxes
}

// RemoveBox takes a box off the screenshot of step i and of all steps after
// it. The steps before keep it.
func (r *Recording) RemoveBox(id, i int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return false
	}
	for k, b := range r.boxes {
		if b.ID == id && !b.in(r.steps[i]).Empty() {
			r.commit(r.steps, r.removed(slices.Clone(r.boxes), k, i), i)
			return true
		}
	}
	return false
}

// ClearBoxes takes all boxes off the screenshot of step i and of all steps
// after it.
func (r *Recording) ClearBoxes(i int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return false
	}
	boxes := slices.Clone(r.boxes)
	changed := false
	for k := len(boxes) - 1; k >= 0; k-- {
		if !boxes[k].in(r.steps[i]).Empty() {
			boxes = r.removed(boxes, k, i)
			changed = true
		}
	}
	if changed {
		r.commit(r.steps, boxes, i)
	}
	return changed
}

// CanUndo tells that there is an edit to take back.
func (r *Recording) CanUndo() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.undo) > 0
}

// CanRedo tells that there is an edit that was taken back.
func (r *Recording) CanRedo() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.redo) > 0
}

// Undo takes the last edit back. It returns the step that the edit was
// about, or the last step when that one is gone, and false when there is no
// edit to take back.
func (r *Recording) Undo() (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.back(&r.undo, &r.redo)
}

// Redo does the edit again that Undo took back.
func (r *Recording) Redo() (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.back(&r.redo, &r.undo)
}

// back makes the last version of from the steps and the boxes, and keeps
// them as they are in to.
func (r *Recording) back(from, to *[]version) (int, bool) {
	n := len(*from)
	if n == 0 {
		return 0, false
	}
	v := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = append(*to, version{r.steps, r.boxes, v.at})
	r.steps, r.boxes = v.steps, v.boxes
	return min(v.at, len(r.steps)-1), true
}
