//go:build !linux && !windows

package rules

import "strings"

func openFiles() map[string]bool { return map[string]bool{} }

// Remote : les partages réseau montés par le Finder sont sous /Volumes, comme les disques : on ne les distingue pas ici.
func Remote(root string) bool { return strings.HasPrefix(root, "//") }
