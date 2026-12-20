package photos

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
)

// Deps is what the route needs.
type Deps struct {
	Auth *auth.Auth
	// Dir is the uploads folder.
	Dir string
}

// Register adds GET /uploads/{filename}: the photos, only to people who are logged in (the family dashboard shows
// every photo, so any login will do) and only from inside the uploads folder.
func Register(api huma.API, d Deps) {
	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_uploaded_file", Method: http.MethodGet, Path: "/uploads/{filename}", Tags: []string{"System"},
		Summary: "Get Uploaded File", Description: "Serve uploaded files only to authenticated users.",
		Responses: map[string]*huma.Response{"200": {
			Description: "The file", Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{}}},
		}},
	}, func(ctx context.Context, in *struct {
		Filename string `path:"filename"`
	}) (*huma.StreamResponse, error) {
		path, err := Path(d.Dir, in.Filename)
		switch {
		case errors.Is(err, ErrInvalid):
			return nil, apierr.New(http.StatusBadRequest, "Invalid filename", nil)
		case errors.Is(err, ErrNotFound):
			if containsSlash(in.Filename) {
				// Never reached Python's route
				return nil, apierr.New(http.StatusNotFound, "Not Found", nil)
			}
			return nil, apierr.New(http.StatusNotFound, "File not found", nil)
		case err != nil:
			return nil, err
		}
		file, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, apierr.New(http.StatusNotFound, "File not found", nil)
		}
		if err != nil {
			return nil, err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}
		return &huma.StreamResponse{Body: func(ctx huma.Context) {
			defer file.Close()
			r, w := humago.Unwrap(ctx)
			// By the extension, as Starlette's FileResponse did (text/plain when it is not known)
			kind := mime.TypeByExtension(filepath.Ext(path))
			if kind == "" {
				kind = "text/plain; charset=utf-8"
			}
			w.Header().Set("Content-Type", kind)
			// Whole, or the part asked for (Range), and 304 for a page that has the photo already
			http.ServeContent(w, r, "", info.ModTime(), file)
		}}, nil
	})
}

func containsSlash(name string) bool {
	for _, c := range name {
		if c == '/' {
			return true
		}
	}
	return false
}
