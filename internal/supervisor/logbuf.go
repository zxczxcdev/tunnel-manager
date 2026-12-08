package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxLogRingLines = 400

type LogLine struct {
	Timestamp string `json:"ts"`
	Text      string `json:"text"`
}

type LogHub struct {
	mu      sync.Mutex
	logsDir string
	buffers map[string][]LogLine
	subs    map[string]map[chan LogLine]struct{}
}

func NewLogHub(logsDir string) *LogHub {
	return &LogHub{
		logsDir: logsDir,
		buffers: make(map[string][]LogLine),
		subs:    make(map[string]map[chan LogLine]struct{}),
	}
}

func (h *LogHub) Append(streamID string, text string) {
	entry := LogLine{
		Timestamp: time.Now().Format("15:04:05"),
		Text:      text,
	}

	h.mu.Lock()
	buf := append(h.buffers[streamID], entry)
	if len(buf) > maxLogRingLines {
		buf = buf[len(buf)-maxLogRingLines:]
	}
	h.buffers[streamID] = buf

	listeners := make([]chan LogLine, 0, len(h.subs[streamID]))
	for ch := range h.subs[streamID] {
		listeners = append(listeners, ch)
	}
	logsDir := h.logsDir
	h.mu.Unlock()

	for _, ch := range listeners {
		select {
		case ch <- entry:
		default:
		}
	}

	if logsDir != "" {
		safeName := strings.NewReplacer(":", "_", "/", "_", "\\", "_").Replace(streamID) + ".log"
		f, err := os.OpenFile(filepath.Join(logsDir, safeName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "[%s] %s\n", entry.Timestamp, entry.Text)
			_ = f.Close()
		}
	}
}

func (h *LogHub) History(streamID string) []LogLine {
	h.mu.Lock()
	defer h.mu.Unlock()
	src := h.buffers[streamID]
	out := make([]LogLine, len(src))
	copy(out, src)
	return out
}

func (h *LogHub) Subscribe(streamID string) ([]LogLine, chan LogLine, func()) {
	ch := make(chan LogLine, 64)
	h.mu.Lock()
	src := h.buffers[streamID]
	hist := make([]LogLine, len(src))
	copy(hist, src)

	if h.subs[streamID] == nil {
		h.subs[streamID] = make(map[chan LogLine]struct{})
	}
	h.subs[streamID][ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		if m, ok := h.subs[streamID]; ok {
			delete(m, ch)
		}
		h.mu.Unlock()
	}
	return hist, ch, unsub
}
