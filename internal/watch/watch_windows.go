package watch

import (
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows sait surveiller tout un arbre avec un seul accès au dossier : rien à ajouter pour les sous-dossiers, et les
// sous-dossiers restent libres d'être renommés ou supprimés.
type tree struct {
	root string
	h    windows.Handle
	out  chan Event
	done chan struct{}
	once sync.Once
}

// New surveille root et tout ce qu'il contient.
func New(root string) (Watcher, error) {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, err
	}
	t := &tree{root: root, h: h, out: make(chan Event, 64), done: make(chan struct{})}
	go t.run()
	return t, nil
}

func (t *tree) run() {
	defer close(t.out)
	defer windows.CloseHandle(t.h)
	ready, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return
	}
	defer windows.CloseHandle(ready)
	// Aligné sur 4 octets, comme l'exige Windows ; 64 Ko au plus pour un disque réseau.
	buf := make([]uint32, 16*1024)
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	for {
		ov := windows.Overlapped{HEvent: ready}
		if err := windows.ReadDirectoryChanges(t.h, (*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*4), true, mask, nil, &ov, 0); err != nil {
			return
		}
		select {
		case <-t.done:
			_ = windows.CancelIoEx(t.h, &ov)
		default:
		}
		var n uint32
		if err := windows.GetOverlappedResult(t.h, &ov, &n, true); err != nil {
			if err == windows.ERROR_NOTIFY_ENUM_DIR {
				n = 0
			} else {
				return // dossier disparu, disque retiré ou surveillance arrêtée
			}
		}
		if n == 0 {
			if !t.send(Event{Lost: true}) {
				return
			}
			continue
		}
		for off := uint32(0); ; {
			fi := (*windows.FileNotifyInformation)(unsafe.Pointer(uintptr(unsafe.Pointer(&buf[0])) + uintptr(off)))
			name := windows.UTF16ToString(unsafe.Slice(&fi.FileName, fi.FileNameLength/2))
			if !t.send(Event{Path: filepath.Join(t.root, name), Write: fi.Action == windows.FILE_ACTION_MODIFIED}) {
				return
			}
			if fi.NextEntryOffset == 0 {
				break
			}
			off += fi.NextEntryOffset
		}
	}
}

func (t *tree) send(e Event) bool {
	select {
	case t.out <- e:
		return true
	case <-t.done:
		return false
	}
}

func (t *tree) Add(string) error     { return nil }
func (t *tree) Remove(string)        {}
func (t *tree) Events() <-chan Event { return t.out }
func (t *tree) Close() {
	t.once.Do(func() { close(t.done); _ = windows.CancelIoEx(t.h, nil) })
}
