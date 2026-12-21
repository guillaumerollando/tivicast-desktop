package engine

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

const maxLog = 1 << 20

// logFile est un journal limité en taille : au plus 1 Mo, plus le précédent.
type logFile struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil || l.size > maxLog {
		if l.f != nil {
			l.f.Close()
			_ = os.Rename(l.path, l.path+".1")
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			l.f = nil
			return 0, err
		}
		l.f, l.size = f, 0
		if i, err := f.Stat(); err == nil {
			l.size = i.Size()
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// NewLog ouvre le journal du dossier de données ; echo reçoit aussi les lignes (nil : personne).
func NewLog(dir string, echo io.Writer) *slog.Logger {
	var w io.Writer = &logFile{path: filepath.Join(dir, "journal.txt")}
	if echo != nil {
		w = io.MultiWriter(w, echo)
	}
	return slog.New(slog.NewTextHandler(w, nil))
}
