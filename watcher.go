package main

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"
)

type GFNEventType int

const (
	EventNone GFNEventType = iota
	EventGameLoading
	EventStreamingStarted
	EventSessionEnded
	EventAppShutdown
)

func (e GFNEventType) String() string {
	switch e {
	case EventGameLoading:
		return "GAME_LOADING"
	case EventStreamingStarted:
		return "STREAMING_STARTED"
	case EventSessionEnded:
		return "SESSION_ENDED"
	case EventAppShutdown:
		return "APP_SHUTDOWN"
	default:
		return "NONE"
	}
}

type GFNEvent struct {
	Type GFNEventType
	Line string
}

// ParseGFNLogLine inspects a single line from GeForce NOW's console.log
// and maps known StreamerManagerService / streamingService markers to lifecycle events.
func ParseGFNLogLine(line string) GFNEventType {
	switch {
	case strings.Contains(line, "Advancing to state: Streaming"),
		strings.Contains(line, "Successfully started streaming, exiting loading state"),
		strings.Contains(line, "streamingService  onStreamingBegin"):
		return EventStreamingStarted

	case strings.Contains(line, "Advancing to state: Done"),
		strings.Contains(line, "Advancing to error state:  TerminalError"),
		strings.Contains(line, "Advancing to error state: TerminalError"):
		return EventSessionEnded

	case strings.Contains(line, "Advancing to state: Loading"):
		return EventGameLoading

	case strings.Contains(line, "Application is shutting down"):
		return EventAppShutdown

	default:
		return EventNone
	}
}

type LogWatcher struct {
	path         string
	pollInterval time.Duration
}

func NewLogWatcher(path string, pollInterval time.Duration) *LogWatcher {
	if pollInterval <= 0 {
		pollInterval = 200 * time.Millisecond
	}
	return &LogWatcher{
		path:         path,
		pollInterval: pollInterval,
	}
}

// Watch tails GeForce NOW's console.log starting from the current EOF,
// automatically recovering when GFN rotates/truncates console.log on app launch.
func (w *LogWatcher) Watch(ctx context.Context, events chan<- GFNEvent) {
	var (
		file   *os.File
		offset int64
		prevFi os.FileInfo
		buf    string
	)

	closeFile := func() {
		if file != nil {
			_ = file.Close()
			file = nil
		}
		prevFi = nil
	}
	defer closeFile()

	// Start at current end of file so old sessions don't trigger actions.
	if f, err := openLogFile(w.path); err == nil {
		if fi, statErr := f.Stat(); statErr == nil {
			offset = fi.Size()
			prevFi = fi
			_, _ = f.Seek(offset, io.SeekStart)
			file = f
		} else {
			_ = f.Close()
		}
	}

	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fi, err := os.Stat(w.path)
			if err != nil {
				// File temporarily missing during rotation or not yet created.
				closeFile()
				offset = 0
				buf = ""
				continue
			}

			rotated := false
			if file == nil {
				rotated = true
			} else if prevFi != nil && !os.SameFile(prevFi, fi) {
				// File was replaced (console.log -> console.log.bak + new console.log).
				rotated = true
			} else if fi.Size() < offset {
				// File was truncated in place.
				rotated = true
			}

			if rotated {
				closeFile()
				f, openErr := openLogFile(w.path)
				if openErr != nil {
					continue
				}
				file = f
				if openedFi, statErr := f.Stat(); statErr == nil {
					prevFi = openedFi
				} else {
					prevFi = fi
				}
				offset = 0
				buf = ""
			}

			if fi.Size() <= offset {
				continue
			}

			if _, seekErr := file.Seek(offset, io.SeekStart); seekErr != nil {
				closeFile()
				continue
			}

			reader := bufio.NewReader(file)
			for {
				chunk, readErr := reader.ReadString('\n')
				if len(chunk) > 0 {
					offset += int64(len(chunk))
					if strings.HasSuffix(chunk, "\n") {
						fullLine := strings.TrimRight(buf+chunk, "\r\n")
						buf = ""
						if ev := ParseGFNLogLine(fullLine); ev != EventNone {
							select {
							case events <- GFNEvent{Type: ev, Line: fullLine}:
							case <-ctx.Done():
								return
							}
						}
					} else {
						buf += chunk
					}
				}
				if readErr != nil {
					break
				}
			}
		}
	}
}
