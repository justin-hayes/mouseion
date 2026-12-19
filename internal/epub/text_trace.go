package epub

// textMark is where one source character of a text node lands: the group it was
// collected into, counted from the start of the document, and the rune offset
// in that group before trimming.
type textMark struct {
	group, offset int
}

// groupSpan is one finalized group: the runes trimmed from its start and the
// length it kept, or a length of zero when the group was dropped as empty.
type groupSpan struct {
	leading, length int
}

// textTrace records, while an extractor runs, where each source character of the
// current text node lands in the unit text. It lets the position locator turn a
// character index into a unit offset using the extractor's own whitespace and
// break rules rather than a copy of them. A nil trace records nothing.
type textTrace struct {
	// token is the index of the token being visited; marks holds, per token, one
	// mark per source character.
	token  int
	marks  map[int][]textMark
	groups []groupSpan
}

func newTextTrace() *textTrace {
	return &textTrace{marks: map[int][]textMark{}}
}

// mark records the source character at index of the current token as landing at
// offset in the group being collected. Characters of a token are marked in order.
func (t *textTrace) mark(index, offset int) {
	if t == nil {
		return
	}
	t.marks[t.token] = append(t.marks[t.token][:index], textMark{group: len(t.groups), offset: offset})
}

// endGroup records the finalized group being collected.
func (t *textTrace) endGroup(leading, length int) {
	if t == nil {
		return
	}
	t.groups = append(t.groups, groupSpan{leading: leading, length: length})
}

// splitGroup rebases marks of the current group at splitOffset into the group
// that follows the split. Callers split one collected group into previous text
// and current text; marks of the previous text stay in the current group, while
// marks of the current text move to the next group index when the previous text
// is flushed first and always lose the split offset.
func (t *textTrace) splitGroup(splitOffset int, previousFlushed bool) {
	if t == nil {
		return
	}
	previous := len(t.groups)
	next := previous
	if previousFlushed {
		next++
	}
	for _, marks := range t.marks {
		for index, mark := range marks {
			if mark.group != previous || mark.offset < splitOffset {
				continue
			}
			marks[index] = textMark{group: next, offset: mark.offset - splitOffset}
		}
	}
}

// detachedTraceGroup marks source characters held outside any finalized group
// while the text before a later block emits its own groups.
const detachedTraceGroup = -1

// detachTail holds the marks at or after splitOffset in group aside, offset by
// splitOffset, so flushing earlier text cannot assign them a group.
func (t *textTrace) detachTail(group, splitOffset int) {
	if t == nil {
		return
	}
	for _, marks := range t.marks {
		for index, mark := range marks {
			if mark.group == group && mark.offset >= splitOffset {
				marks[index] = textMark{group: detachedTraceGroup, offset: mark.offset - splitOffset}
			}
		}
	}
}

// attachTail puts detached marks into the next group to be finalized.
func (t *textTrace) attachTail() {
	if t == nil {
		return
	}
	next := len(t.groups)
	for _, marks := range t.marks {
		for index, mark := range marks {
			if mark.group == detachedTraceGroup {
				marks[index].group = next
			}
		}
	}
}

// unitOffset is the rune offset in the unit text of a mark. A character in a
// dropped group lands where the next kept group starts. It is false when the
// mark names a group that never finalized.
func (t *textTrace) unitOffset(mark textMark) (int, bool) {
	if mark.group >= len(t.groups) {
		return 0, false
	}
	start := 0 // where the next kept group begins
	for index, group := range t.groups {
		if index == mark.group {
			return start + max(0, min(mark.offset-group.leading, group.length)), true
		}
		if group.length > 0 {
			start += group.length + len(groupSeparator)
		}
	}
	return 0, false
}
