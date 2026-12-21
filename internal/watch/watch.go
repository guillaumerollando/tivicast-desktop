// Package watch surveille un dossier partagé sans jamais l'interroger régulièrement : c'est le système qui prévient.
package watch

// Event est un changement dans le dossier surveillé.
type Event struct {
	// Path est le chemin complet de ce qui a changé.
	Path string
	// Write : un fichier est en train d'être écrit (il existait déjà).
	Write bool
	// Lost : des changements ont été manqués, il faut tout relire.
	Lost bool
}

// Watcher prévient des changements d'un dossier et de ses sous-dossiers.
type Watcher interface {
	// Add surveille un sous-dossier (sans effet si le système surveille déjà tout l'arbre).
	Add(dir string) error
	// Remove arrête de surveiller un sous-dossier disparu.
	Remove(dir string)
	Events() <-chan Event
	Close()
}
