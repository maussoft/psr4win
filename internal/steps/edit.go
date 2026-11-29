package steps

import (
	"image"
	"slices"
)

// After the recording its steps can be edited: a description changed, a
// step deleted, a part of a screenshot masked. Every edit can be taken back
// and done again, as often as there were edits.
//
// An edit never changes a step where it is. It puts a changed copy of the
// step in a new list, so the lists of before stay as they were and to undo
// is to take the list of before. A copy of a step shares its screenshot
// with the step it was made of, so a list costs little.

// version is the list of steps before or after an edit.
type version struct {
	steps []*Step
	at    int // the step that the edit was about
}

// commit makes list the steps, as an edit about step at.
func (r *Recording) commit(list []*Step, at int) {
	r.undo = append(r.undo, version{r.steps, at})
	r.redo = nil
	r.steps = list
}

// change replaces step i by a copy that fn changed. It reports false, and
// nothing happens, when there is no step i or fn reports that it changed
// nothing.
func (r *Recording) change(i int, fn func(s *Step) bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return false
	}
	s := *r.steps[i]
	if !fn(&s) {
		return false
	}
	list := slices.Clone(r.steps)
	list[i] = &s
	r.commit(list, i)
	return true
}

// SetText gives step i the text that the user wrote.
func (r *Recording) SetText(i int, text string) bool {
	return r.change(i, func(s *Step) bool {
		if s.Text == text {
			return false
		}
		s.Text, s.Edited = text, true
		return true
	})
}

// Delete removes step i.
func (r *Recording) Delete(i int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return false
	}
	r.commit(slices.Delete(slices.Clone(r.steps), i, i+1), i)
	return true
}

// AddBox blacks out a part of the screenshot of step i, given in the
// pixels of the screenshot. What is outside the screenshot is cut off.
func (r *Recording) AddBox(i int, box image.Rectangle) bool {
	return r.change(i, func(s *Step) bool {
		box = box.Intersect(image.Rect(0, 0, s.Width, s.Height))
		if s.Image == nil || box.Empty() {
			return false
		}
		s.Boxes = append(slices.Clone(s.Boxes), box)
		return true
	})
}

// ClearBoxes removes the boxes from the screenshot of step i.
func (r *Recording) ClearBoxes(i int) bool {
	return r.change(i, func(s *Step) bool {
		if len(s.Boxes) == 0 {
			return false
		}
		s.Boxes = nil
		return true
	})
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

// back makes the last version of from the steps and keeps the steps as
// they are in to.
func (r *Recording) back(from, to *[]version) (int, bool) {
	n := len(*from)
	if n == 0 {
		return 0, false
	}
	v := (*from)[n-1]
	*from = (*from)[:n-1]
	*to = append(*to, version{r.steps, v.at})
	r.steps = v.steps
	return min(v.at, len(r.steps)-1), true
}
