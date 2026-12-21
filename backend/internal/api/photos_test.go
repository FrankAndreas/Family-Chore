package api_test

// Photo uploads and serving them (Task 4): POST /tasks/{id}/upload-photo and GET /uploads/{filename}. Invented pictures
// are made here; the HEIC is a small sample the pictures module of the family hub tests with.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub/fakehub"
	"github.com/frankandreas/family-hub/go/pictures"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
)

func canvas(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return img
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, canvas(w, h), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, canvas(50, 40)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := gif.Encode(&b, canvas(50, 40), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func heicBytes(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../photos/testdata/heic.heic")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// bmpBytes is a 2 x 2 BMP, which Pillow opened and the photos don't take.
func bmpBytes() []byte {
	return []byte{'B', 'M', 70, 0, 0, 0, 0, 0, 0, 0, 54, 0, 0, 0, 40, 0, 0, 0, 2, 0, 0, 0, 2, 0, 0, 0, 1, 0, 24, 0, 0, 0, 0, 0,
		16, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0}
}

// form is a multipart body with the file as the field "file".
func form(t *testing.T, contentType string, data []byte) (io.Reader, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	part, err := w.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(data)
	w.Close()
	return &body, w.FormDataContentType()
}

func upload(t *testing.T, s *apitest.Server, instance int64, headers apitest.Headers, contentType string, data []byte) *apitest.Response {
	t.Helper()
	body, kind := form(t, contentType, data)
	req := httptest.NewRequest("POST", fmt.Sprintf("/tasks/%d/upload-photo", instance), body)
	req.Header.Set("Content-Type", kind)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return s.Serve(req)
}

// uploadTask is a photo-verification task with an instance of the person.
func uploadTask(s *apitest.Server, person int64) int64 {
	task := s.InsertTask(apitest.Task{Name: "PhotoTask", BasePoints: 10, RoleID: s.RoleID("Admin"), DefaultDueTime: "12:00", RequiresPhoto: true})
	return s.InsertInstance(task, person, apitest.Today, "PENDING")
}

func adminID(t *testing.T, s *apitest.Server) int64 {
	t.Helper()
	wantStatus(t, s.As(admin).Get("/users/me"), 200)
	return row(t, s, admin).ID
}

var photoURL = regexp.MustCompile(`^/uploads/[0-9a-f]{32}\.webp$`)

func isWebP(data []byte) bool {
	return len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

const cannotProcess = "Cannot process image. Format may be unsupported (e.g. HEIC without plugin)."

func TestUploadPhotoForbiddenForOtherUser(t *testing.T) {
	// Non-admin cannot upload a photo for a task that belongs to another user
	s := apitest.New(t)
	adminInstance := uploadTask(s, adminID(t, s))
	s.AddPerson("ChildUploader", "Child")

	resp := upload(t, s, adminInstance, bearer("ChildUploader"), "image/jpeg", []byte("\xff\xd8\xff"))
	wantError(t, resp, 403, "Not authorized to upload photo for this task")
}

func TestUploadPhotoStoresAWebPAndNamesItOnTheInstance(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	resp := upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 2000, 1000))
	wantStatus(t, resp, 200)
	got := resp.JSON()
	url, _ := got["completion_photo_url"].(string)
	if !photoURL.MatchString(url) {
		t.Fatalf("completion_photo_url = %v", got["completion_photo_url"])
	}
	if got["id"] != float64(instance) || got["status"] != "PENDING" || got["task"] == nil || got["user"] == nil {
		t.Fatalf("answer = %v", got)
	}
	data, err := os.ReadFile(filepath.Join(s.Uploads, strings.TrimPrefix(url, "/uploads/")))
	if err != nil || !isWebP(data) {
		t.Fatalf("stored file: %v, WebP: %v", err, isWebP(data))
	}
	var stored string
	if err := s.DB.Conn.QueryRow("SELECT completion_photo_url FROM task_instances WHERE id = ?", instance).Scan(&stored); err != nil || stored != url {
		t.Fatalf("stored url = %q, %v", stored, err)
	}
}

func TestUploadByTheOwnerThenCompleteGoesToReview(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("PhotoKid", "Admin")
	instance := uploadTask(s, kid)
	wantStatus(t, upload(t, s, instance, bearer("PhotoKid"), "image/png", pngBytes(t)), 200)
	done := s.As("PhotoKid").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil)
	wantStatus(t, done, 200)
	if done.JSON()["status"] != "IN_REVIEW" {
		t.Fatalf("status = %v", done.JSON()["status"])
	}
}

func TestUploadNeedsAnExistingInstance(t *testing.T) {
	s := apitest.New(t)
	wantError(t, upload(t, s, 9999, bearer(admin), "image/jpeg", jpegBytes(t, 20, 20)), 404, "Task instance not found")
}

func TestUploadMustBeAnImageByItsContentType(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	wantError(t, upload(t, s, instance, bearer(admin), "text/plain", []byte("hello")), 400, "File must be an image")
	wantError(t, upload(t, s, instance, bearer(admin), "", jpegBytes(t, 20, 20)), 400, "File must be an image")
}

func TestUploadWithoutAFileIs422(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	// No form at all, and a form whose "file" is plain text
	resp := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/upload-photo", instance), nil)
	wantStatus(t, resp, 422)
	want := []any{map[string]any{"type": "missing", "loc": []any{"body", "file"}, "msg": "Field required"}}
	if !reflect.DeepEqual(resp.Detail(), want) {
		t.Fatalf("detail = %v", resp.Detail())
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	w.WriteField("file", "just text")
	w.Close()
	req := httptest.NewRequest("POST", fmt.Sprintf("/tasks/%d/upload-photo", instance), &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", bearer(admin)["Authorization"])
	resp = s.Serve(req)
	wantStatus(t, resp, 422)
}

func TestUploadAcceptsHEIC(t *testing.T) {
	// An iPhone's photo: Python refused it ("HEIC without plugin"), the Go backend takes it
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	resp := upload(t, s, instance, bearer(admin), "image/heic", heicBytes(t))
	wantStatus(t, resp, 200)
	if url, _ := resp.JSON()["completion_photo_url"].(string); !photoURL.MatchString(url) {
		t.Fatalf("completion_photo_url = %v", resp.JSON()["completion_photo_url"])
	}
}

func TestUploadAcceptsJPEGPNGAndGIF(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	for kind, data := range map[string][]byte{"image/jpeg": jpegBytes(t, 30, 30), "image/png": pngBytes(t), "image/gif": gifBytes(t)} {
		wantStatus(t, upload(t, s, instance, bearer(admin), kind, data), 200)
	}
}

func TestUploadRefusesBMP(t *testing.T) {
	// Pillow opened a BMP; the photos are JPEG, PNG, WebP, GIF and HEIC only. The answer is Python's for a picture it
	// can't read, and nothing is stored
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	wantError(t, upload(t, s, instance, bearer(admin), "image/bmp", bmpBytes()), 400, cannotProcess)
	wantError(t, upload(t, s, instance, bearer(admin), "image/jpeg", []byte("\xff\xd8\xff")), 400, cannotProcess)
	if left, _ := filepath.Glob(filepath.Join(s.Uploads, "*")); len(left) > 0 {
		t.Fatalf("files left: %v", left)
	}
	var url *string
	s.DB.Conn.QueryRow("SELECT completion_photo_url FROM task_instances WHERE id = ?", instance).Scan(&url)
	if url != nil {
		t.Fatalf("url = %q", *url)
	}
}

func TestUploadOverTenMB(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	const limit = 10 * 1024 * 1024
	wantError(t, upload(t, s, instance, bearer(admin), "image/jpeg", make([]byte, limit+1)), 413, "File too large. Maximum upload size is 10 MB.")
	// Exactly 10 MB is taken in: it is the picture that is wrong, not the size
	wantError(t, upload(t, s, instance, bearer(admin), "image/jpeg", make([]byte, limit)), 400, cannotProcess)
	// Far over the limit of the whole form: the same answer
	wantStatus(t, upload(t, s, instance, bearer(admin), "image/jpeg", make([]byte, limit+2*1024*1024)), 413)
}

func TestUploadRateLimit(t *testing.T) {
	// 20 a minute per client, as Python's slowapi; off when TESTING is True
	s := apitest.New(t, apitest.WithSettings(config.Settings{Testing: "False", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores"}))
	instance := uploadTask(s, adminID(t, s))
	for i := 1; i <= 20; i++ {
		resp := upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8))
		if resp.Status != 200 {
			t.Fatalf("upload %d: %d %s", i, resp.Status, resp.Body)
		}
	}
	resp := upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8))
	wantStatus(t, resp, 429)
	if got := resp.JSON()["error"]; got != "Rate limit exceeded: 20 per 1 minute" {
		t.Fatalf("answer = %s", resp.Body)
	}
	// Another client (address) is not held up, and the minute ends
	body, kind := form(t, "image/jpeg", jpegBytes(t, 8, 8))
	req := httptest.NewRequest("POST", fmt.Sprintf("/tasks/%d/upload-photo", instance), body)
	req.RemoteAddr = "198.51.100.9:4000"
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", bearer(admin)["Authorization"])
	wantStatus(t, s.Serve(req), 200)
	s.Clock.Advance(61 * time.Second)
	wantStatus(t, upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)), 200)
}

func TestUploadRateLimitIsOffWhenTesting(t *testing.T) {
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	for i := 1; i <= 25; i++ {
		if resp := upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)); resp.Status != 200 {
			t.Fatalf("upload %d: %d %s", i, resp.Status, resp.Body)
		}
	}
}

func TestUploadRateLimitCountsOnlyRequestsLoggedIn(t *testing.T) {
	// slowapi counts after the login: refused logins don't use the allowance of the address
	s := apitest.New(t, apitest.WithSettings(config.Settings{Testing: "False", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores"}))
	instance := uploadTask(s, adminID(t, s))
	for range 30 {
		wantStatus(t, upload(t, s, instance, nil, "image/jpeg", jpegBytes(t, 8, 8)), 401)
	}
	wantStatus(t, upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)), 200)
}

// slowUpload sends an upload whose file part stalls after its first bytes until release is closed, and answers the
// response.
func slowUpload(t *testing.T, url string, instance int64, token string, started chan<- struct{}, release <-chan struct{}) (*http.Response, error) {
	t.Helper()
	pr, pw := io.Pipe()
	w := multipart.NewWriter(pw)
	go func() {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
		header.Set("Content-Type", "image/jpeg")
		part, _ := w.CreatePart(header)
		data := jpegBytes(t, 30, 30)
		part.Write(data[:len(data)/2])
		close(started)
		<-release
		part.Write(data[len(data)/2:])
		w.Close()
		pw.Close()
	}()
	req, _ := http.NewRequest("POST", fmt.Sprintf("%s/tasks/%d/upload-photo", url, instance), pr)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	return http.DefaultClient.Do(req)
}

func TestUploadDoesNotHoldDatabase(t *testing.T) {
	// A child's photo comes in slowly over a phone connection while a parent opens the review queue: the upload must
	// not hold the one SQLite connection while its body is still arriving
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	srv := httptest.NewServer(s.Handler)
	defer srv.Close()
	started, release := make(chan struct{}), make(chan struct{})
	type result struct {
		resp *http.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := slowUpload(t, srv.URL, instance, fakehub.Token(admin), started, release)
		done <- result{resp, err}
	}()
	<-started
	time.Sleep(100 * time.Millisecond) // the server is reading the file part by now
	queue := make(chan *apitest.Response, 1)
	go func() { queue <- s.As(admin).Get("/tasks/review-queue") }()
	select {
	case r := <-queue:
		wantStatus(t, r, 200)
	case <-time.After(3 * time.Second):
		t.Fatal("the review queue waited for the upload")
	}
	close(release)
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	defer r.resp.Body.Close()
	if r.resp.StatusCode != 200 {
		body, _ := io.ReadAll(r.resp.Body)
		t.Fatalf("upload: %d %s", r.resp.StatusCode, body)
	}
}

func TestUploadBodyThatStallsIsCutOff(t *testing.T) {
	// Reading a request body has a deadline (2 minutes in the app; shortened here): a client that stops sending
	// doesn't hold the request for ever
	s := apitest.New(t, apitest.WithBodyTime(300*time.Millisecond))
	instance := uploadTask(s, adminID(t, s))
	srv := httptest.NewServer(s.Handler)
	defer srv.Close()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	type result struct {
		resp *http.Response
		err  error
	}
	done := make(chan result, 1)
	go func() {
		resp, err := slowUpload(t, srv.URL, instance, fakehub.Token(admin), started, release)
		done <- result{resp, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("the client got no answer: %v", r.err)
		}
		defer r.resp.Body.Close()
		got, _ := io.ReadAll(r.resp.Body)
		if r.resp.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(got), "Request body took too long to arrive") {
			t.Fatalf("answer = %d %s, want 408 Request body took too long to arrive", r.resp.StatusCode, got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a body that stalls was waited for")
	}
	var url *string
	s.DB.Conn.QueryRow("SELECT completion_photo_url FROM task_instances WHERE id = ?", instance).Scan(&url)
	if url != nil {
		t.Fatalf("a cut off upload was stored: %q", *url)
	}
}

// serving

func storedPhoto(t *testing.T, s *apitest.Server) (name string, data []byte) {
	t.Helper()
	instance := uploadTask(s, adminID(t, s))
	resp := upload(t, s, instance, bearer(admin), "image/png", pngBytes(t))
	wantStatus(t, resp, 200)
	name = strings.TrimPrefix(resp.JSON()["completion_photo_url"].(string), "/uploads/")
	data, err := os.ReadFile(filepath.Join(s.Uploads, name))
	if err != nil {
		t.Fatal(err)
	}
	return name, data
}

func TestUploadsServedOnlyWithLogin(t *testing.T) {
	s := apitest.New(t)
	name, data := storedPhoto(t, s)
	wantError(t, s.Do("GET", "/uploads/"+name, nil), 401, "not_logged_in")
	resp := s.As(admin).Get("/uploads/" + name)
	wantStatus(t, resp, 200)
	if !bytes.Equal(resp.Body, data) || resp.Header.Get("Content-Type") != "image/webp" {
		t.Fatalf("content type %q, %d bytes (stored %d)", resp.Header.Get("Content-Type"), len(resp.Body), len(data))
	}
	// A child is logged in, too: the family dashboard shows every photo
	s.AddPerson("Kid", "Child")
	wantStatus(t, s.As("Kid").Get("/uploads/"+name), 200)
	wantError(t, s.As(admin).Get("/uploads/"+strings.Repeat("0", 32)+".webp"), 404, "File not found")
}

func TestUploadsAreServedInPartsToo(t *testing.T) {
	s := apitest.New(t)
	name, data := storedPhoto(t, s)
	resp := s.Do("GET", "/uploads/"+name, nil, bearer(admin), apitest.Headers{"Range": "bytes=0-3"})
	wantStatus(t, resp, 206)
	if !bytes.Equal(resp.Body, data[:4]) {
		t.Fatalf("part = %q", resp.Body)
	}
}

func TestUploadsPathTraversal(t *testing.T) {
	s := apitest.New(t)
	storedPhoto(t, s)
	root := filepath.Dir(s.Uploads)
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("the secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(s.Uploads, "link.webp")); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(s.Uploads, "sub"), 0o755)
	os.WriteFile(filepath.Join(s.Uploads, "sub", "inner.webp"), []byte("inner"), 0o644)
	for _, path := range []string{
		"/uploads/..%2Fsecret.txt", "/uploads/%2e%2e%2fsecret.txt", "/uploads/..", "/uploads/%2e%2e", "/uploads/sub%2Finner.webp",
		"/uploads/..%5Csecret.txt", "/uploads/link.webp", "/uploads/sub", "/uploads/%00", "/uploads//etc/passwd",
		"/uploads/....%2F%2Fsecret.txt",
	} {
		resp := s.As(admin).Get(path)
		if resp.Status == 200 || strings.Contains(string(resp.Body), "secret") || strings.Contains(string(resp.Body), "inner") {
			t.Errorf("GET %s: %d %q", path, resp.Status, resp.Body)
		}
	}
	// The symlink out of the folder is Python's "Invalid filename"
	wantError(t, s.As(admin).Get("/uploads/link.webp"), 400, "Invalid filename")
	wantError(t, s.As(admin).Get("/uploads/..%2Fsecret.txt"), 404, "Not Found")
}

func TestUploadIsStoredWhenTheClientHangsUpWhileItWaitsForLibvips(t *testing.T) {
	// The whole photo has arrived and waits for its turn (one picture is converted at a time) when the phone goes out of
	// range: Python stored it; writes finish when the client hangs up
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	srv := httptest.NewServer(s.Handler)
	defer srv.Close()

	// Keep libvips' one slot busy with a big picture
	var big bytes.Buffer
	if err := png.Encode(&big, canvas(3500, 3500)); err != nil {
		t.Fatal(err)
	}
	busy := make(chan struct{})
	go func() {
		defer close(busy)
		pictures.Process(context.Background(), big.Bytes(), pictures.Options{
			Formats: []pictures.Format{pictures.PNG}, MaxPixels: 64_000_000, Edge: 1280, ThumbEdge: 64,
			Output: pictures.OutputWebP, Quality: 82, ThumbQuality: 50,
		})
	}()
	time.Sleep(20 * time.Millisecond)

	body, kind := form(t, "image/jpeg", jpegBytes(t, 30, 30))
	ctx, hangUp := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/tasks/%d/upload-photo", srv.URL, instance), body)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", "Bearer "+fakehub.Token(admin))
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	time.Sleep(60 * time.Millisecond) // the whole body is in, the picture waits for the slot
	hangUp()
	<-gone
	<-busy

	deadline := time.Now().Add(10 * time.Second)
	for {
		var url *string
		s.DB.Conn.QueryRow("SELECT completion_photo_url FROM task_instances WHERE id = ?", instance).Scan(&url)
		if url != nil {
			if _, err := os.Stat(filepath.Join(s.Uploads, strings.TrimPrefix(*url, "/uploads/"))); err != nil {
				t.Fatalf("the row names a file that isn't there: %v", err)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the photo of a client that hung up was lost")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestUploadLimitCountsPerPath(t *testing.T) {
	// slowapi keys the count on the client and the request path: an upload for another instance has its own 20 a minute
	s := apitest.New(t, apitest.WithSettings(config.Settings{Testing: "False", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores"}))
	me := adminID(t, s)
	first, second := uploadTask(s, me), uploadTask(s, me)
	for i := 1; i <= 20; i++ {
		if resp := upload(t, s, first, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)); resp.Status != 200 {
			t.Fatalf("upload %d: %d %s", i, resp.Status, resp.Body)
		}
	}
	wantStatus(t, upload(t, s, first, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)), 429)
	wantStatus(t, upload(t, s, second, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)), 200)
}

func TestUploadLimitDoesNotCountARequestWithoutAFile(t *testing.T) {
	// FastAPI answers 422 before slowapi's wrapper runs, so it is not counted
	s := apitest.New(t, apitest.WithSettings(config.Settings{Testing: "False", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores"}))
	instance := uploadTask(s, adminID(t, s))
	for range 5 {
		wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/upload-photo", instance), nil), 422)
	}
	for i := 1; i <= 20; i++ {
		if resp := upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)); resp.Status != 200 {
			t.Fatalf("upload %d: %d %s", i, resp.Status, resp.Body)
		}
	}
	wantStatus(t, upload(t, s, instance, bearer(admin), "image/jpeg", jpegBytes(t, 8, 8)), 429)
}

// afterEOF runs hook once, when the reader is read to its end.
type afterEOF struct {
	io.Reader
	hook func()
}

func (r *afterEOF) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF && r.hook != nil {
		r.hook()
		r.hook = nil
	}
	return n, err
}

func TestUploadIsStoredWhenTheClientHangsUpWhileLibvipsWorksOnItsPhoto(t *testing.T) {
	// The slot is free, so the photo is taken at once, and the phone goes out of range while libvips decodes it (the
	// picture is big, so that takes longer than the pause): Python stored it; writes finish when the client hangs up
	s := apitest.New(t)
	instance := uploadTask(s, adminID(t, s))
	srv := httptest.NewServer(s.Handler)
	defer srv.Close()

	body, kind := form(t, "image/jpeg", jpegBytes(t, 6000, 6000))
	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	sent := &afterEOF{Reader: body, hook: func() {
		// the request is out: hang up 5 ms after, while the server is converting
		time.AfterFunc(5*time.Millisecond, hangUp)
	}}
	req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/tasks/%d/upload-photo", srv.URL, instance), sent)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("Authorization", "Bearer "+fakehub.Token(admin))
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("the client was to hang up before the answer, got %d", resp.StatusCode)
	}

	deadline := time.Now().Add(15 * time.Second)
	for {
		var url *string
		s.DB.Conn.QueryRow("SELECT completion_photo_url FROM task_instances WHERE id = ?", instance).Scan(&url)
		if url != nil {
			if _, err := os.Stat(filepath.Join(s.Uploads, strings.TrimPrefix(*url, "/uploads/"))); err != nil {
				t.Fatalf("the row names a file that isn't there: %v", err)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the photo of a client that hung up while libvips worked was lost")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
