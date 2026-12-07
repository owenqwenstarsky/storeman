package tui

// listState tracks a cursor and scroll offset over n rows.
type listState struct {
	cursor int
	offset int
}

// clamp keeps cursor and offset valid for n rows and a viewport of height h.
func (l *listState) clamp(n, h int) {
	if n <= 0 {
		l.cursor, l.offset = 0, 0
		return
	}
	if l.cursor >= n {
		l.cursor = n - 1
	}
	if l.cursor < 0 {
		l.cursor = 0
	}
	if h < 1 {
		h = 1
	}
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+h {
		l.offset = l.cursor - h + 1
	}
	if l.offset > n-h {
		l.offset = max(0, n-h)
	}
	if l.offset < 0 {
		l.offset = 0
	}
}

// move moves the cursor by delta, skipping rows where skip returns true.
func (l *listState) move(delta, n int, skip func(int) bool) {
	if n == 0 {
		return
	}
	target := l.cursor + delta
	if target < 0 {
		target = 0
	}
	if target >= n {
		target = n - 1
	}
	if skip != nil {
		dir := 1
		if delta < 0 {
			dir = -1
		}
		t := target
		for t >= 0 && t < n && skip(t) {
			t += dir
		}
		if t < 0 || t >= n {
			// Fall back to searching the other direction.
			t = target
			for t >= 0 && t < n && skip(t) {
				t -= dir
			}
		}
		if t < 0 || t >= n {
			return
		}
		target = t
	}
	l.cursor = target
}

// visible returns the [start, end) range of rows to draw.
func (l *listState) visible(n, h int) (int, int) {
	l.clamp(n, h)
	end := l.offset + h
	if end > n {
		end = n
	}
	return l.offset, end
}

// navKey applies common navigation keys; it reports whether key was used.
func (l *listState) navKey(key string, n, h int, skip func(int) bool) bool {
	switch key {
	case "up", "k":
		l.move(-1, n, skip)
	case "down", "j":
		l.move(1, n, skip)
	case "pgup", "ctrl+u":
		l.move(-max(1, h-1), n, skip)
	case "pgdown", "ctrl+d":
		l.move(max(1, h-1), n, skip)
	case "home", "g":
		l.cursor = 0
		l.move(0, n, skip)
		if skip != nil && n > 0 && skip(l.cursor) {
			l.move(1, n, skip)
		}
	case "end", "G":
		l.cursor = n - 1
		if skip != nil && n > 0 && skip(l.cursor) {
			l.move(-1, n, skip)
		}
	default:
		return false
	}
	l.clamp(n, h)
	return true
}
