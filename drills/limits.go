package drills

import (
	"bytes"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"time"
)

// Nothing here may grow for ever, however long a drill stays open. With the
// copies that Wireshark needs, one drill takes about 1 GB of disk at the very most.
const (
	maxLog       = 16 << 20  // one part's log, or eight hours of the busiest drill
	maxRecording = 200 << 20 // all the recorders of one drill together
)

// idleLimit is how long a drill may stay open while nobody uses its page.
var idleLimit = 8 * time.Hour

// partLog is a part's log. When it is full, it keeps the first lines, which show
// how the drill began, and the newest.
type partLog struct {
	file *os.File
	size int64
}

func openLog(file string) (*partLog, error) {
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &partLog{f, info.Size()}, nil
}

// Write never fails: a part would stop if its log did, such as on a full disk.
func (l *partLog) Write(p []byte) (int, error) {
	if l.size+int64(len(p)) > maxLog {
		l.shorten()
	}
	if l.size+int64(len(p)) <= maxLog {
		n, _ := l.file.Write(p)
		l.size += int64(n)
	}
	return len(p), nil
}

const leftOut = `{"msg":"The lab left out lines here, because this log was full."}` + "\n"

func (l *partLog) shorten() {
	text, err := io.ReadAll(io.NewSectionReader(l.file, 0, 2*maxLog))
	if err != nil {
		return
	}
	if l.size = int64(len(text)); l.size < maxLog/2 {
		return // a learner has emptied it
	}
	first, last := text[:maxLog/4], text[l.size-maxLog/4:]
	first = first[:bytes.LastIndexByte(first, '\n')+1]
	last = last[bytes.IndexByte(last, '\n')+1:]
	if l.file.Truncate(0) != nil {
		return
	}
	n, _ := l.file.Write(bytes.Join([][]byte{first, last}, []byte(leftOut)))
	l.size = int64(n)
}

// recording is the file of one recorder. All the recorders of a drill share what
// is left. One that gets an error here stops.
type recording struct {
	file *os.File
	left *atomic.Int64
}

func (r recording) Write(p []byte) (int, error) {
	if r.left.Add(-int64(len(p))) < 0 {
		return 0, errors.New("the recording is full")
	}
	return r.file.Write(p)
}

func newRoom() *atomic.Int64 {
	left := new(atomic.Int64)
	left.Store(maxRecording)
	return left
}
