package httpapi

import (
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"net/http"
	"strings"
)

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Name string `json:"name"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	q.Name = strings.TrimSpace(q.Name)
	if q.Name == "" || len(q.Name) > 100 {
		fail(w, 400, errors.New("name must contain 1–100 characters"))
		return
	}
	u := domain.User{ID: domain.ID(), Name: q.Name, Levels: []string{"info", "warn", "error"}}
	roots := a.Service.Library.RootsStatus()
	destination := ""
	if len(roots) > 0 {
		destination = roots[0].ID
	}
	music := domain.Recipe{ID: domain.ID(), UserID: u.ID, Name: "Music", Mode: "audio", AudioFormat: "mp3", Destination: destination, FilenameTemplate: "%(artist)s - %(title)s.%(ext)s", EmbedThumbnail: true, EmbedMetadata: true, CleanupRules: []string{}}
	video := domain.Recipe{ID: domain.ID(), UserID: u.ID, Name: "Video", Mode: "video", AudioFormat: "mp3", Destination: destination, FilenameTemplate: "%(title)s [%(id)s].%(ext)s", EmbedMetadata: true, CleanupRules: []string{}}
	u.DefaultRecipeID = video.ID
	e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		if len(st.Users) >= 100 {
			return errors.New("profile limit reached")
		}
		st.Users = append(st.Users, u)
		st.Recipes = append(st.Recipes, music, video)
		return nil
	})
	if e != nil {
		fail(w, 400, e)
		return
	}
	JSON(w, 201, u)
}
func (a *API) users(w http.ResponseWriter, r *http.Request, p []string, user string) {
	if len(p) != 3 || r.Method != "PUT" {
		http.NotFound(w, r)
		return
	}
	if p[2] != user {
		fail(w, 403, errors.New("select the profile before editing it"))
		return
	}
	var q struct {
		Name    *string `json:"name"`
		Default *string `json:"default_recipe_id"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	var result domain.User
	e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		for i := range st.Users {
			u := &st.Users[i]
			if u.ID != user {
				continue
			}
			if q.Name != nil {
				v := strings.TrimSpace(*q.Name)
				if v == "" || len(v) > 100 {
					return errors.New("name must contain 1–100 characters")
				}
				u.Name = v
			}
			if q.Default != nil {
				if _, ok := st.RecipeFor(*q.Default, user); !ok {
					return errors.New("default recipe must belong to selected profile")
				}
				u.DefaultRecipeID = *q.Default
			}
			result = *u
			return nil
		}
		return errors.New("user not found")
	})
	if e != nil {
		fail(w, 400, e)
	} else {
		JSON(w, 200, result)
	}
}
