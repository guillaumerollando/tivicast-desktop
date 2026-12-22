package rules

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// openFiles : les fichiers ouverts en ce moment par les programmes de l'utilisateur (un lecteur vidéo, une copie…). Une
// vidéo ouverte n'est jamais déplacée : on attend qu'elle soit refermée.
func openFiles() map[string]bool {
	out := map[string]bool{}
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, p := range procs {
		if _, err := strconv.Atoi(p.Name()); err != nil {
			continue
		}
		dir := filepath.Join("/proc", p.Name(), "fd")
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue // programme d'un autre utilisateur, ou déjà fini
		}
		for _, fd := range fds {
			if t, err := os.Readlink(filepath.Join(dir, fd.Name())); err == nil && strings.HasPrefix(t, "/") {
				out[t] = true
			}
		}
	}
	return out
}

// Remote : le dossier est sur un disque réseau monté sur ce PC (NFS, Samba, sshfs, gvfs…), pas sur un disque de ce PC.
func Remote(root string) bool {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	defer f.Close()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	best, kind := "", ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// 36 35 98:0 /mnt1 /mnt/parent rw,noatime master:1 - ext3 /dev/root rw
		fields := strings.Fields(sc.Text())
		sep := -1
		for i, x := range fields {
			if x == "-" {
				sep = i
				break
			}
		}
		if len(fields) < 5 || sep < 0 || sep+1 >= len(fields) {
			continue
		}
		mount := unescape(fields[4])
		if (root == mount || strings.HasPrefix(root, strings.TrimSuffix(mount, "/")+"/")) && len(mount) >= len(best) {
			best, kind = mount, fields[sep+1]
		}
	}
	return remoteKind(kind)
}

func remoteKind(kind string) bool {
	switch kind {
	case "nfs", "nfs4", "cifs", "smb3", "smbfs", "9p", "afs", "ceph", "davfs", "fuse.sshfs", "fuse.gvfsd-fuse", "fuse.rclone", "fuse.davfs2", "fuse.s3fs":
		return true
	}
	return false
}

// unescape : mountinfo écrit les espaces « \040 ».
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
