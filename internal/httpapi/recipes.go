package httpapi

import (
	"errors"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/jobs"
	"net/http"
)

func (a *API) recipes(w http.ResponseWriter, r *http.Request, p []string, user string, st domain.State) {
	if len(p) == 3 && p[2] == "preview" && r.Method == "POST" {
		var q struct {
			RecipeID string           `json:"recipe_id"`
			Recipe   *domain.Recipe   `json:"recipe"`
			Item     domain.MediaItem `json:"item"`
		}
		if e := decode(w, r, &q); e != nil {
			fail(w, 400, e)
			return
		}
		recipe, ok := st.RecipeFor(q.RecipeID, user)
		if q.Recipe != nil {
			recipe = *q.Recipe
			ok = true
		}
		if !ok {
			fail(w, 400, errors.New("select a recipe"))
			return
		}
		if e := domain.ValidateRecipe(recipe); e != nil {
			fail(w, 400, e)
			return
		}
		ext := "mkv"
		if recipe.Mode == "audio" {
			ext = "mp3"
		}
		preview, e := domain.Render(recipe, q.Item, ext)
		if e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 200, preview)
		}
		return
	}
	if len(p) >= 4 && p[3] == "redownload" {
		a.recipeRedownload(w, r, p, user, st)
		return
	}
	if r.Method == "DELETE" && len(p) == 3 {
		e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
			if _, ok := st.RecipeFor(p[2], user); !ok {
				return errors.New("recipe not found")
			}
			for _, u := range st.Users {
				if u.ID == user && u.DefaultRecipeID == p[2] {
					return errors.New("choose another default recipe first")
				}
			}
			for _, s := range st.Subscriptions {
				if s.UserID == user && s.RecipeID == p[2] {
					return errors.New("choose another recipe for subscriptions first")
				}
			}
			for _, f := range st.Files {
				if f.RecipeID == p[2] {
					return errors.New("this recipe has library history; keep or edit it so its outputs can still be redownloaded")
				}
			}
			for _, j := range st.Jobs {
				if j.RecipeID == p[2] {
					return errors.New("this recipe has download history; keep or edit it so retries preserve their settings")
				}
			}
			st.ArchivedRecipes[p[2]] = true
			return nil
		})
		if e != nil {
			fail(w, 400, e)
		} else {
			JSON(w, 200, map[string]bool{"archived": true})
		}
		return
	}
	if (r.Method != "POST" || len(p) != 2) && (r.Method != "PUT" || len(p) != 3) {
		http.NotFound(w, r)
		return
	}
	var q domain.Recipe
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	q.ID = domain.ID()
	q.UserID = user
	if r.Method == "PUT" {
		q.ID = p[2]
	}
	if q.CleanupRules == nil {
		q.CleanupRules = []string{}
	}
	if e := domain.ValidateRecipe(q); e != nil {
		fail(w, 400, e)
		return
	}
	if _, e := a.Service.Library.Target(q.Destination, ".gather-validation"); e != nil {
		fail(w, 400, e)
		return
	}
	e := a.Service.Store.Update(r.Context(), func(st *domain.State) error {
		if r.Method == "POST" {
			var n int
			for _, v := range st.Recipes {
				if v.UserID == user && !st.ArchivedRecipes[v.ID] {
					n++
				}
			}
			if n >= 100 {
				return errors.New("recipe limit reached")
			}
			st.Recipes = append(st.Recipes, q)
			return nil
		}
		for i, v := range st.Recipes {
			if v.ID == q.ID && v.UserID == user && !st.ArchivedRecipes[v.ID] {
				st.Recipes[i] = q
				return nil
			}
		}
		return errors.New("recipe not found")
	})
	if e != nil {
		fail(w, 400, e)
	} else {
		status := 200
		if r.Method == "POST" {
			status = 201
		}
		JSON(w, status, q)
	}
}
func (a *API) recipeRedownload(w http.ResponseWriter, r *http.Request, p []string, user string, st domain.State) {
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	recipe, ok := st.RecipeFor(p[2], user)
	if !ok {
		fail(w, 404, errors.New("recipe not found"))
		return
	}
	files := []domain.File{}
	for _, f := range st.Files {
		if !f.Temporary && f.RecipeID == recipe.ID && f.SourceURL != "" {
			files = append(files, f)
		}
	}
	if len(p) == 5 && p[4] == "estimate" {
		JSON(w, 200, a.estimate(r.Context(), recipe, files))
		return
	}
	var q struct {
		Confirmed bool `json:"confirmed"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	if !q.Confirmed {
		fail(w, 400, errors.New("explicit confirmation is required"))
		return
	}
	out := jobs.SubmitResult{Jobs: []domain.Job{}}
	batchKey := r.Header.Get("Idempotency-Key")
	if batchKey == "" {
		batchKey = domain.ID()
	}
	for _, f := range files {
		res, e := a.Service.Submit(r.Context(), user, jobs.SubmitRequest{URLs: []string{f.SourceURL}, RecipeID: recipe.ID, Mode: "archive", Redownload: true, ReplaceID: f.ID}, "recipe-redownload:"+batchKey+":"+f.ID)
		if e != nil {
			out.Conflicts = append(out.Conflicts, res.Conflicts...)
			continue
		}
		out.Jobs = append(out.Jobs, res.Jobs...)
	}
	JSON(w, 202, out)
}
func (a *API) preview(w http.ResponseWriter, r *http.Request, user string) {
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	var q struct {
		URL string `json:"url"`
	}
	if e := decode(w, r, &q); e != nil {
		fail(w, 400, e)
		return
	}
	d, e := a.Service.Discover(r.Context(), user, q.URL)
	if e != nil {
		fail(w, 400, e)
	} else {
		JSON(w, 202, map[string]string{"discovery_id": d.ID, "state": d.State})
	}
}
