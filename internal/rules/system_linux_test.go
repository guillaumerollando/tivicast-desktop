package rules

import "testing"

// remoteKind et unescape n'existent que sous Linux (lecture de /proc/self/mountinfo).
func TestTypesDeDisques(t *testing.T) {
	if remoteKind("ext4") || remoteKind("fuseblk") || !remoteKind("cifs") || !remoteKind("fuse.gvfsd-fuse") || unescape(`/mnt/mes\040films`) != "/mnt/mes films" {
		t.Error("types de disques")
	}
}
