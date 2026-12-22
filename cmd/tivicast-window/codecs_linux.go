package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/godbus/dbus/v5"
)

// Modules de lecture vidéo (Linux). Une vidéo lancée dans une page qui ne se lit pas, faute de décodeurs (H.264, AAC…
// que GStreamer range dans des paquets à part) : « Installer » les ajoute par PackageKit, le service d'installation du
// système. C'est le système qui demande le mot de passe, dans sa propre fenêtre ; rien à taper. Le paquet .deb de
// Tivicast les installe déjà (packaging/linux/nfpm.yaml) : ceci sert à qui l'a installé autrement.

var codecPackages = []string{"gstreamer1.0-libav", "gstreamer1.0-plugins-bad"}

const (
	pkFilterNotInstalled = 1 << 3  // PK_FILTER_ENUM_NOT_INSTALLED
	pkFilterNewest       = 1 << 16 // PK_FILTER_ENUM_NEWEST
	pkFilterArch         = 1 << 18 // PK_FILTER_ENUM_ARCH
	pkOnlyTrusted        = 1 << 1  // PK_TRANSACTION_FLAG_ENUM_ONLY_TRUSTED
	pkExitSuccess        = 1       // PK_EXIT_ENUM_SUCCESS
	pkExitCancelled      = 3       // PK_EXIT_ENUM_CANCELLED (mot de passe refusé…)
)

var errCancelled = errors.New("annulé")

// pkRun crée une transaction PackageKit, appelle method et rend les paquets annoncés jusqu'à la fin.
func pkRun(ctx context.Context, bus *dbus.Conn, method string, args ...any) ([]string, error) {
	var path dbus.ObjectPath
	if err := bus.Object("org.freedesktop.PackageKit", "/org/freedesktop/PackageKit").
		CallWithContext(ctx, "org.freedesktop.PackageKit.CreateTransaction", 0).Store(&path); err != nil {
		return nil, err
	}
	const iface = "org.freedesktop.PackageKit.Transaction"
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(iface)}
	if err := bus.AddMatchSignalContext(ctx, match...); err != nil {
		return nil, err
	}
	defer bus.RemoveMatchSignalContext(context.Background(), match...)
	signals := make(chan *dbus.Signal, 64)
	bus.Signal(signals)
	defer bus.RemoveSignal(signals)
	t := bus.Object("org.freedesktop.PackageKit", path)
	// interactive : le système peut demander le mot de passe (polkit).
	_ = t.CallWithContext(ctx, iface+".SetHints", 0, []string{"interactive=true", "locale=" + "C"}).Err
	if err := t.CallWithContext(ctx, iface+"."+method, 0, args...).Err; err != nil {
		return nil, err
	}
	var ids []string
	var failure error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case s := <-signals:
			if s.Path != path {
				continue
			}
			switch s.Name {
			case iface + ".Package":
				if len(s.Body) >= 2 {
					if id, ok := s.Body[1].(string); ok {
						ids = append(ids, id)
					}
				}
			case iface + ".ErrorCode":
				failure = errors.New("PackageKit")
			case iface + ".Finished":
				exit, _ := s.Body[0].(uint32)
				switch {
				case exit == pkExitSuccess && failure == nil:
					return ids, nil
				case exit == pkExitCancelled:
					return nil, errCancelled
				case failure != nil:
					return nil, failure
				}
				return nil, errors.New("PackageKit")
			}
		}
	}
}

// installCodecs : les modules manquants, installés par le système. Rend « done », « cancelled » ou « failed ».
func installCodecs(ctx context.Context) string {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return "failed"
	}
	defer bus.Close()
	missing, err := pkRun(ctx, bus, "Resolve", uint64(pkFilterNotInstalled|pkFilterNewest|pkFilterArch), codecPackages)
	if err != nil {
		return "failed"
	}
	if len(missing) == 0 {
		return "done" // déjà là : il suffit de recharger la page
	}
	switch _, err := pkRun(ctx, bus, "InstallPackages", uint64(pkOnlyTrusted), missing); {
	case err == nil:
		return "done"
	case errors.Is(err, errCancelled):
		return "cancelled"
	}
	return "failed"
}

func codecRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /window/web/codecs", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"result": installCodecs(ctx)})
	})
}
