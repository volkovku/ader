package bookexport

import (
	"fmt"
	"sort"
	"strings"

	"ader/internal/book"
)

type structure struct {
	ids        map[string]string
	images     map[string]string
	resources  []string
	imageIndex map[string]int
	chapterIDs map[*book.Block]string
	chapters   []book.TOCEntry
}

func indexBook(b *book.Book) structure {
	s := structure{ids: make(map[string]string), images: make(map[string]string), imageIndex: map[string]int{}, chapterIDs: map[*book.Block]string{}}
	add := func(id string) {
		if id != "" && s.ids[id] == "" {
			s.ids[id] = fmt.Sprintf("target%d", len(s.ids)+1)
		}
	}
	var visit func([]book.Block)
	visit = func(blocks []book.Block) {
		for _, block := range blocks {
			add(block.ID)
			for _, run := range block.Inlines {
				add(run.ID)
			}
			visit(block.Children)
		}
	}
	visit(b.Contents)
	if len(b.TOC) == 0 {
		s.indexChapters(b.Contents)
	}
	for name, resource := range b.Resources {
		switch resource.MediaType {
		case "image/png", "image/jpeg", "image/gif":
			if len(resource.Data) > 0 {
				s.resources = append(s.resources, name)
			}
		}
	}
	sort.Strings(s.resources)
	for i, name := range s.resources {
		extension := map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif"}[b.Resources[name].MediaType]
		s.imageIndex[name] = i + 1
		s.images[name] = fmt.Sprintf("image%d.%s", i+1, extension)
	}
	return s
}

func (s structure) link(target string) string {
	if !strings.HasPrefix(target, "#") {
		return target
	}
	if id := s.ids[target[1:]]; id != "" {
		return "#" + id
	}
	return ""
}

func (s *structure) indexChapters(blocks []book.Block) {
	for i := range blocks {
		b := &blocks[i]
		if b.Kind == book.TitlePage {
			continue
		}
		if b.Kind != book.ChapterTitle && b.Kind != book.Heading {
			s.indexChapters(b.Children)
			continue
		}
		var title strings.Builder
		for _, run := range b.Inlines {
			title.WriteString(run.Text)
		}
		for _, part := range b.Children {
			if title.Len() > 0 {
				title.WriteByte(' ')
			}
			for _, run := range part.Inlines {
				title.WriteString(run.Text)
			}
		}
		label := strings.Join(strings.Fields(title.String()), " ")
		if label == "" {
			continue
		}
		id := b.ID
		if id == "" {
			id = fmt.Sprintf("chapter%d", len(s.ids)+1)
			for s.ids[id] != "" {
				id += "x"
			}
			s.ids[id] = fmt.Sprintf("target%d", len(s.ids)+1)
			s.chapterIDs[b] = id
		}
		s.chapters = append(s.chapters, book.TOCEntry{Title: label, TargetID: id})
	}
}
