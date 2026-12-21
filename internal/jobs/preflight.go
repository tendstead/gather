package jobs

import (
	"context"
	"github.com/tendstead/gather/internal/domain"
	"strings"
)

// Preflight rejects known and plausible duplicates before fetching media bytes.
// An explicit different destination acknowledges copy intent; final path
// reservations still prevent any overwrite of unrelated physical files.
func (s *Service) Preflight(ctx context.Context, j domain.Job, item domain.MediaItem) error {
	if j.Mode == "browser" && !j.Keep || j.AllowDuplicate {
		return nil
	}
	st, e := s.Store.Read(ctx)
	if e != nil {
		return e
	}
	preview, e := domain.Render(j.Recipe, item, "mp3")
	if e != nil {
		return e
	}
	norm := func(v string) string { return strings.ToLower(strings.Join(strings.Fields(v), " ")) }
	for _, f := range st.Files {
		if f.ID == j.ReplaceID || f.Temporary {
			continue
		}
		compatible := f.RecipeID == "" || f.RecipeID == j.RecipeID
		for _, r := range st.Recipes {
			if r.ID == f.RecipeID && r.Mode == j.Recipe.Mode {
				compatible = true
			}
		}
		if !compatible {
			continue
		}
		if f.SourceID == item.ID || f.SourceURL == j.URL {
			return ErrConflict
		}
		if norm(f.Title) == norm(preview.Title) && norm(f.Artist) == norm(preview.Artist) && norm(f.Title) != "" {
			return ErrConflict
		}
	}
	return nil
}
