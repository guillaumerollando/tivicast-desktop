package rules

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rollandostudio/tivicast-desktop/internal/catalog"
	"github.com/rollandostudio/tivicast-desktop/internal/config"
	"github.com/rollandostudio/tivicast-desktop/internal/titles"
)

// errShort : la copie vers l'autre disque n'a pas la taille de l'original. L'original reste où il était.
var errShort = errors.New("copie incomplète")

// errOtherDisk : le renommage ne peut pas traverser les disques, il faut copier.
var errOtherDisk = errors.New("autre disque")

// Rename déplace un fichier sur le même disque sans jamais écraser : fs.ErrExist si la place est prise, errOtherDisk si
// la destination est sur un autre disque. Remplacé dans les tests pour simuler un autre disque.
var renameFile = rename

// companions : les fichiers posés à côté d'une vidéo qui portent son nom (« Film.srt », « Film.fr.srt », « Film.nfo »,
// « Film-poster.jpg »…). Un fichier qui irait mieux avec une autre vidéo au nom plus long (« Film.Partie2.srt ») reste à
// celle-là. Les autres vidéos ne sont jamais des compagnons.
func companions(dir, video string) []string {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	stem := func(n string) string { return strings.TrimSuffix(n, path.Ext(n)) }
	var videos []string
	for _, e := range list {
		if catalog.IsVideo(e.Name()) {
			videos = append(videos, stem(e.Name()))
		}
	}
	mine := stem(video)
	var out []string
	for _, e := range list {
		n := e.Name()
		if !e.Type().IsRegular() || n == video || catalog.IsVideo(n) || strings.HasPrefix(n, ".") {
			continue
		}
		owner := ""
		for _, v := range videos {
			if belongs(n, v) && len(v) > len(owner) {
				owner = v
			}
		}
		if owner == mine {
			out = append(out, n)
		}
	}
	return out
}

func belongs(name, stem string) bool {
	rest, ok := strings.CutPrefix(name, stem)
	return ok && rest != "" && strings.ContainsRune(".-_", rune(rest[0]))
}

// busy : une vidéo ou un de ses fichiers est en lecture ici, sur une télé, un téléphone, ou ouvert par un autre programme.
func (s *Service) busy(id string, paths []string, open map[string]bool) bool {
	for _, p := range paths {
		if open[p] {
			return true
		}
	}
	return s.env.Busy != nil && s.env.Busy(id, paths)
}

// move déplace une vidéo et ses compagnons, puis le dit au catalogue. skip : la raison si rien n'a été fait.
func (s *Service) move(p plan, local map[string]Folder, open map[string]bool) (Move, string, error) {
	from, to := local[p.item.Folder], local[p.toFolder]
	if from.ID == "" || to.ID == "" {
		return Move{}, "gone", nil
	}
	src := from.Join(p.item.Path)
	i, err := os.Lstat(src)
	if err != nil {
		return Move{}, "gone", nil // déjà parti : le catalogue suivra
	}
	if !i.Mode().IsRegular() {
		return Move{}, "gone", nil
	}
	dir, name := dirOf(p.item.Path), path.Base(p.item.Path)
	comps := companions(filepath.Dir(src), name)
	paths := []string{src}
	for _, c := range comps {
		paths = append(paths, filepath.Join(filepath.Dir(src), c))
	}
	if s.busy(p.item.ID, paths, open) {
		return Move{}, "", ErrBusy
	}
	toDir, toName := dirOf(p.to), path.Base(p.to)
	oldStem, newStem := strings.TrimSuffix(name, path.Ext(name)), strings.TrimSuffix(toName, path.Ext(toName))
	ext := path.Ext(toName)
	// Une place libre pour la vidéo et tous ses compagnons ensemble : « Film (2).mkv » et « Film (2).srt ».
	var pairs []Pair
	numbered := false
	for n := 1; ; n++ {
		stem := newStem
		if n > 1 {
			stem = fmt.Sprintf("%s (%d)", newStem, n)
			numbered = true
		}
		pairs = []Pair{{From: p.item.Path, To: path.Join(toDir, stem+ext)}}
		for _, c := range comps {
			pairs = append(pairs, Pair{From: path.Join(dir, c), To: path.Join(toDir, stem+strings.TrimPrefix(c, oldStem))})
		}
		free := true
		for _, pr := range pairs {
			if taken(from.Join(pr.From), to.Join(pr.To)) {
				free = false
				break
			}
		}
		if free {
			break
		}
		if n == 50 {
			return Move{}, "taken", nil
		}
	}
	if err := os.MkdirAll(to.Join(toDir), 0o755); err != nil {
		return Move{}, "", err
	}
	m := Move{Video: p.item.ID, Title: titles.Parse(p.item.Path).Title, FromFolder: from.ID, ToFolder: to.ID, Kinds: p.kinds, Numbered: numbered}
	for i, pr := range pairs {
		if err := moveFile(from.Join(pr.From), to.Join(pr.To)); err != nil {
			if i == 0 {
				return Move{}, "", err // la vidéo n'a pas bougé : rien n'a changé
			}
			s.env.Log.Warn("fichier compagnon resté en place", "err", err)
			continue
		}
		m.Files = append(m.Files, pr)
	}
	s.moved(p.item, m, false)
	return m, "", nil
}

// moved dit au catalogue et aux fiches où est la vidéo maintenant. back : annulation.
func (s *Service) moved(it catalog.Item, m Move, back bool) {
	where := func(pr Pair) string {
		if back {
			return pr.From
		}
		return pr.To
	}
	was := func(pr Pair) string {
		if back {
			return pr.To
		}
		return pr.From
	}
	folder := m.ToFolder
	if back {
		folder = m.FromFolder
	}
	moved := map[string]string{}
	for _, pr := range m.Files[1:] {
		moved[was(pr)] = where(pr)
	}
	var subs []catalog.Subtitle
	for _, sub := range it.Subtitles {
		if n, ok := moved[sub.Path]; ok {
			sub.Path = n
			subs = append(subs, sub)
		}
	}
	if err := s.env.Move(m.Video, folder, where(m.Files[0]), subs); err != nil {
		s.env.Log.Warn("catalogue non prévenu du rangement, il relira le dossier", "err", err)
	}
	if s.env.Alias != nil {
		s.env.Alias(titles.Parse(was(m.Files[0])).Key, titles.Parse(where(m.Files[0])).Key)
	}
}

// back remet une vidéo à sa place. Ce qui ne peut pas revenir (place reprise entre-temps, fichier parti) est dit.
func (s *Service) back(m Move, local map[string]Folder) (Move, []Skip) {
	from, to := local[m.FromFolder], local[m.ToFolder]
	var skips []Skip
	done := m
	done.Files = nil
	if from.ID == "" || to.ID == "" {
		return done, []Skip{{Name: path.Base(m.Files[0].From), Reason: "gone"}}
	}
	for i, pr := range m.Files {
		now, was := to.Join(pr.To), from.Join(pr.From)
		if _, err := os.Lstat(now); err != nil {
			if i == 0 {
				return done, []Skip{{Name: path.Base(pr.From), Reason: "gone"}}
			}
			continue
		}
		if taken(now, was) {
			if i == 0 {
				return done, []Skip{{Name: path.Base(pr.From), Reason: "taken"}}
			}
			skips = append(skips, Skip{Name: path.Base(pr.From), Reason: "taken"})
			continue
		}
		err := os.MkdirAll(filepath.Dir(was), 0o755)
		if err == nil {
			err = moveFile(now, was)
		}
		if err != nil {
			if i == 0 {
				return done, []Skip{{Name: path.Base(pr.From), Reason: reason(err)}}
			}
			skips = append(skips, Skip{Name: path.Base(pr.From), Reason: reason(err)})
			continue
		}
		done.Files = append(done.Files, pr)
	}
	it := catalog.Item{ID: m.Video}
	for _, x := range s.env.Items() {
		if x.ID == m.Video {
			it = x
		}
	}
	s.moved(it, done, true)
	return done, skips
}

// taken : la place dst est prise par un autre fichier que src (sur un disque qui ignore les majuscules, « Film.mkv » et
// « film.mkv » sont le même fichier : ce n'est pas une collision).
func taken(src, dst string) bool {
	d, err := os.Lstat(dst)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	s, err := os.Lstat(src)
	return err != nil || !os.SameFile(s, d)
}

// moveFile déplace un fichier sans jamais écraser. Sur le même disque, c'est un renommage ; sinon une copie complète,
// vérifiée (taille), datée comme l'original, et l'original n'est retiré qu'après.
func moveFile(src, dst string) error {
	err := renameFile(src, dst)
	if !errors.Is(err, errOtherDisk) {
		return err
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), ".tivicast-"+config.RandomID(8)+".part") // caché : le catalogue l'ignore
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		if i, e := os.Stat(tmp); e != nil || i.Size() != info.Size() {
			err = errShort
		}
	}
	if err == nil {
		err = os.Chtimes(tmp, info.ModTime(), info.ModTime()) // même date : le catalogue et les téléphones le reconnaissent
	}
	if err == nil {
		err = renameFile(tmp, dst) // même disque que dst : jamais d'écrasement
	}
	if err != nil {
		_ = os.Remove(tmp) // seulement notre copie inachevée
		return err
	}
	in.Close()
	if err := os.Remove(src); err != nil {
		// La copie est complète et à sa place : l'original reste en double, c'est dit dans le journal.
		return fmt.Errorf("original resté en place : %w", err)
	}
	return nil
}
