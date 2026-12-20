package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/memtrim"
	"github.com/frankandreas/family-chore/backend-go/internal/photos"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// storeWithin bounds waiting for libvips' turn, converting and storing a photo that has arrived.
const storeWithin = 2 * time.Minute

// maxForm bounds the whole form of an upload: the photo's limit and a MiB for the rest of the form.
const maxForm = photos.MaxBytes + 1024*1024

// Body_upload_task_photo_tasks__instance_id__upload_photo_post is the upload's form in the API document (FastAPI's name
// for it).
type Body_upload_task_photo_tasks__instance_id__upload_photo_post struct {
	File string `json:"file" format:"binary"`
}

// registerUpload adds POST /tasks/{instance_id}/upload-photo. The form is read from the request itself, as it streams
// in: a photo is read, converted and written while the database's one connection is free for the others.
func registerUpload(api huma.API, d Deps) {
	op := huma.Operation{
		OperationID: "upload_task_photo", Method: http.MethodPost, Path: "/tasks/{instance_id}/upload-photo",
		Tags: []string{"Tasks"}, Summary: "Upload Task Photo",
		Description: "Upload a photo for task verification using multipart/form-data.\n\nAccepts JPEG, PNG, WebP, GIF and " +
			"HEIC pictures. The file is read into memory, then compressed to WebP (max 1280x1280 px, quality 82) before " +
			"being written to disk. This avoids serving raw 10 MB uploads.",
		Middlewares: huma.Middlewares{d.Auth.Middleware(api)},
	}
	huma.Register(api, op, func(ctx context.Context, in *struct {
		InstanceID int64 `path:"instance_id"`
	}) (*instanceOut, error) {
		return d.uploadPhoto(ctx, in.InstanceID)
	})
	// Documented once registered, as Huma would read a body it is given
	doc := api.OpenAPI()
	form := reflect.TypeFor[Body_upload_task_photo_tasks__instance_id__upload_photo_post]()
	doc.Paths[op.Path].Post.RequestBody = &huma.RequestBody{
		Required: true, Content: map[string]*huma.MediaType{
			"multipart/form-data": {Schema: doc.Components.Schemas.Schema(form, true, "")},
		},
	}
}

// rateLimited is the answer slowapi's handler gave: 429 and {"error": "Rate limit exceeded: 20 per 1 minute"}.
type rateLimited struct {
	Message string `json:"error"`
}

func (e *rateLimited) Error() string  { return e.Message }
func (e *rateLimited) GetStatus() int { return http.StatusTooManyRequests }

// allow counts the upload against the limit: 20 a minute per client address and request path (Python: slowapi's
// "20/minute", keyed on the address and the path, so every instance has its own count). It is asked once the form's
// file is reached: FastAPI answered a form without a file (422) before the decorator counted, and a login that failed
// before it too. Off with TESTING=True (Limiter nil).
func (d Deps) allow(r *http.Request) error {
	if d.Limiter == nil {
		return nil
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !d.Limiter.Allow(host + " " + r.URL.Path) {
		return &rateLimited{Message: "Rate limit exceeded: 20 per 1 minute"}
	}
	return nil
}

func (d Deps) uploadPhoto(ctx context.Context, id int64) (*instanceOut, error) {
	defer memtrim.Soon()
	me, admin := auth.User(ctx), auth.IsAdmin(ctx)
	req := auth.Request(ctx)
	data, err := readFile(req, func(contentType string) error {
		if err := d.allow(req); err != nil {
			return err
		}
		inst, err := d.DB.Q.GetInstance(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return apierr.New(http.StatusNotFound, "Task instance not found", nil)
		}
		if err != nil {
			return err
		}
		if !admin && inst.UserID != me.ID {
			return apierr.New(http.StatusForbidden, "Not authorized to upload photo for this task", nil)
		}
		if !strings.HasPrefix(contentType, "image/") {
			return apierr.New(http.StatusBadRequest, "File must be an image", nil)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The whole photo is here: from now on it is stored even if the client hangs up (writes finish; Python did), within
	// a bound so a stuck libvips can't hold for ever
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeWithin)
	defer cancel()
	// Output is always WebP regardless of input format
	webp, err := photos.Convert(ctx, data)
	data = nil
	if errors.Is(err, photos.ErrUnreadable) {
		return nil, apierr.New(http.StatusBadRequest, "Cannot process image. Format may be unsupported (e.g. HEIC without plugin).", nil)
	}
	if err != nil {
		return nil, err
	}
	name, err := photos.Save(d.UploadsDir, webp)
	if err != nil {
		return nil, err
	}
	var out schemas.TaskInstance
	err = d.DB.Tx(ctx, func(tx *db.Queries) error {
		if _, err := tx.GetInstance(ctx, id); errors.Is(err, sql.ErrNoRows) {
			// Deleted while the photo was converted
			return apierr.New(http.StatusNotFound, "Task instance not found", nil)
		} else if err != nil {
			return err
		}
		if err := tx.SetInstancePhoto(ctx, q.SetInstancePhotoParams{
			CompletionPhotoUrl: sql.NullString{String: "/uploads/" + name, Valid: true}, ID: id,
		}); err != nil {
			return err
		}
		out, err = instanceFull(ctx, tx, id)
		return err
	})
	if err != nil {
		// No row, no file: nothing could ever serve or remove it
		if rmErr := photos.Remove(d.UploadsDir, name); rmErr != nil {
			slog.Error("A photo without an instance is left", "error", rmErr)
		}
		return nil, err
	}
	return &instanceOut{out}, nil
}

// readFile reads the form's "file" as it streams in. check is asked once the file's part is reached, before its content
// is read, with the part's content type: it answers the refusals that don't need the picture. A file of more than the
// limit is refused with 413 having read one byte past it. A form without a file is 422, as FastAPI's.
func readFile(r *http.Request, check func(contentType string) error) ([]byte, error) {
	body := http.MaxBytesReader(nil, r.Body, maxForm)
	r.Body = body
	// After a refusal the rest is read (up to the limit), for a client that sends its whole request before it looks at
	// the answer: it would find the connection closed
	defer io.Copy(io.Discard, body)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, noFile()
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, noFile()
		}
		if err != nil {
			return nil, formError(err)
		}
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if _, isFile := params["filename"]; params["name"] != "file" || !isFile {
			continue
		}
		if err := check(part.Header.Get("Content-Type")); err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(io.LimitReader(part, photos.MaxBytes+1)); err != nil {
			return nil, formError(err)
		}
		if buf.Len() > photos.MaxBytes {
			return nil, apierr.New(http.StatusRequestEntityTooLarge, "File too large. Maximum upload size is 10 MB.", nil)
		}
		return buf.Bytes(), nil
	}
}

func noFile() error {
	return &apierr.Error{Status: http.StatusUnprocessableEntity, Detail: []apierr.ValidationItem{
		{Type: "missing", Loc: []any{"body", "file"}, Msg: "Field required"},
	}}
}

// formError is a form that can't be read: too long a wait for the client is 408, past the limit of the whole form the
// file is too large, anything else a 400.
func formError(err error) error {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return apierr.New(http.StatusRequestEntityTooLarge, "File too large. Maximum upload size is 10 MB.", nil)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return apierr.New(http.StatusRequestTimeout, "Request body took too long to arrive", nil)
	}
	return apierr.New(http.StatusBadRequest, "There was an error parsing the body", nil)
}
