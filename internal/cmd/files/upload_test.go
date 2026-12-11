package files

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunUpload_UploadsWithoutSharing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "poster.png")
	require.NoError(t, os.WriteFile(path, []byte("\x89PNG\r\n\x1a\nposter"), 0o600))

	var uploaded []byte
	var completed map[string]interface{}
	var serverURL string
	c, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			assert.Equal(t, "poster.png", r.URL.Query().Get("filename"))
			assert.Equal(t, "14", r.URL.Query().Get("length"))
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "upload_url": serverURL + "/upload", "file_id": "F0POSTER1"})
		case "/upload":
			uploaded, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		case "/files.completeUploadExternal":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&completed))
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	})
	defer server.Close()
	serverURL = server.URL

	out := captureOutput(t, func() {
		require.NoError(t, runUpload(path, "Poster, second draft", c))
	})

	assert.Equal(t, "\x89PNG\r\n\x1a\nposter", string(uploaded))
	_, shared := completed["channel_id"]
	assert.False(t, shared, "a file uploaded this way is shared nowhere: %v", completed)
	assert.NotContains(t, completed, "thread_ts")
	assert.NotContains(t, completed, "initial_comment")
	assert.Equal(t, []interface{}{map[string]interface{}{"id": "F0POSTER1", "title": "Poster, second draft"}}, completed["files"])
	assert.Equal(t, "ID: F0POSTER1\nName: poster.png\nSize: 14 B\n", out)
}

func TestRunUpload_TitleDefaultsToTheFileName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "art.gif")
	require.NoError(t, os.WriteFile(path, []byte("GIF89a"), 0o600))
	var completed map[string]interface{}
	var serverURL string
	c, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "upload_url": serverURL + "/upload", "file_id": "F0ART"})
		case "/upload":
			w.WriteHeader(http.StatusOK)
		case "/files.completeUploadExternal":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&completed))
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
		}
	})
	defer server.Close()
	serverURL = server.URL
	captureOutput(t, func() { require.NoError(t, runUpload(path, "", c)) })
	assert.Equal(t, "art.gif", completed["files"].([]interface{})[0].(map[string]interface{})["title"])
}

func TestRunUpload_RefusesWhatIsNotAFile(t *testing.T) {
	dir := t.TempDir()
	err := runUpload(dir, "", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not a regular file")
	err = runUpload(filepath.Join(dir, "gone.png"), "", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot access file")
}

func TestRunUpload_ReportsAFailedUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "art.png")
	require.NoError(t, os.WriteFile(path, []byte("png"), 0o600))
	c, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": "missing_scope"})
	})
	defer server.Close()
	err := runUpload(path, "", c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "get upload URL")
	assert.Contains(t, err.Error(), "missing_scope")
}

func TestRunUpload_NamesTheStepThatFailed(t *testing.T) {
	for _, step := range []struct{ name, failing, want string }{
		{"upload", "/upload", "upload file"},
		{"complete", "/files.completeUploadExternal", "complete upload"},
	} {
		t.Run(step.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "art.png")
			require.NoError(t, os.WriteFile(path, []byte("png"), 0o600))
			var serverURL string
			c, server := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == step.failing {
					if r.URL.Path == "/upload" {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": false, "error": "file_upload_failed"})
					return
				}
				switch r.URL.Path {
				case "/files.getUploadURLExternal":
					_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "upload_url": serverURL + "/upload", "file_id": "F0ART"})
				case "/upload":
					w.WriteHeader(http.StatusOK)
				}
			})
			defer server.Close()
			serverURL = server.URL
			out := captureOutput(t, func() {
				err := runUpload(path, "", c)
				require.Error(t, err)
				assert.Contains(t, err.Error(), step.want)
			})
			assert.NotContains(t, out, "ID:", "no ID is printed for a file that did not finish uploading")
		})
	}
}

func TestNewUploadCmd_TakesFileTitleAsWell(t *testing.T) {
	cmd := newUploadCmd()
	require.NoError(t, cmd.ParseFlags([]string{"--file-title", "Poster"}))
	assert.Equal(t, "Poster", cmd.Flags().Lookup("title").Value.String(), "both names set the one title")
	assert.True(t, cmd.Flags().Lookup("file-title").Hidden)
}
