package control

import (
	"sync"

	"golang.org/x/sys/windows"
)

var systemLang = sync.OnceValue(func() string {
	l, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(l) == 0 {
		return ""
	}
	return l[0]
})
