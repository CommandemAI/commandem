package playstore

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strconv"
)

// Endpoints (androidpublisher v3):
//
//	GET  .../edits/{id}/tracks                         edits.tracks.list
//	GET  .../edits/{id}/tracks/{track}                 edits.tracks.get
//	PUT  .../edits/{id}/tracks/{track}                 edits.tracks.update
//	POST /upload/.../edits/{id}/bundles?uploadType=media  edits.bundles.upload
//
// https://developers.google.com/android-publisher/api-ref/rest/v3/edits.tracks
// https://developers.google.com/android-publisher/api-ref/rest/v3/edits.bundles
//
// The upload URI and its query parameters are documented at
// https://developers.google.com/android-publisher/api-ref/rest/v3/edits.bundles/upload
// (POST https://androidpublisher.googleapis.com/upload/androidpublisher/v3/applications/{packageName}/edits/{editId}/bundles).
// That page does not state a MIME type, a size limit or a resumable URI, so
// this client sends a simple media upload (uploadType=media) as
// application/octet-stream and does not retry it: a repeat after an
// ambiguous failure could hit a version-code conflict inside the same edit.

// LocalizedText is one release-notes entry.
type LocalizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}

// TrackRelease mirrors the TrackRelease resource.
type TrackRelease struct {
	Name         string          `json:"name,omitempty"`
	VersionCodes []string        `json:"versionCodes"`
	Status       string          `json:"status"`
	ReleaseNotes []LocalizedText `json:"releaseNotes,omitempty"`
}

// Track mirrors the Track resource.
type Track struct {
	Track    string         `json:"track"`
	Releases []TrackRelease `json:"releases"`
}

// Codes returns every versionCode on the track, across all its releases.
func (t Track) Codes() []int64 {
	var out []int64
	for _, r := range t.Releases {
		for _, s := range r.VersionCodes {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

// UploadedBundle is the answer to edits.bundles.upload.
type UploadedBundle struct {
	VersionCode int64  `json:"versionCode"`
	SHA1        string `json:"sha1"`
	SHA256      string `json:"sha256"`
}

// ListTracks returns every track in an edit.
func (c *Client) ListTracks(edit string) ([]Track, error) {
	var out struct {
		Tracks []Track `json:"tracks"`
	}
	err := c.retry503(func() error { return c.do("GET", c.editsURL()+"/"+url.PathEscape(edit)+"/tracks", "", nil, &out) })
	return out.Tracks, err
}

// GetTrack returns one track (edits.tracks.get).
func (c *Client) GetTrack(edit, track string) (Track, error) {
	var t Track
	err := c.do("GET", c.editsURL()+"/"+url.PathEscape(edit)+"/tracks/"+url.PathEscape(track), "", nil, &t)
	return t, err
}

// UpdateTrack replaces one track's releases (edits.tracks.update).
func (c *Client) UpdateTrack(edit string, t Track) error {
	b, _ := json.Marshal(t)
	return c.retry503(func() error {
		return c.do("PUT", c.editsURL()+"/"+url.PathEscape(edit)+"/tracks/"+url.PathEscape(t.Track), "application/json", b, nil)
	})
}

// UploadBundle sends an .aab into an open edit.
func (c *Client) UploadBundle(edit, path string) (UploadedBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return UploadedBundle{}, err
	}
	u := c.UploadURL + "/upload/androidpublisher/v3/applications/" + url.PathEscape(c.Package) + "/edits/" +
		url.PathEscape(edit) + "/bundles" + uploadMediaQuery
	var out UploadedBundle
	if err := c.do("POST", u, "application/octet-stream", data, &out); err != nil {
		return out, err
	}
	if out.VersionCode == 0 {
		return out, errors.New("androidpublisher accepted the bundle but reported no versionCode")
	}
	return out, nil
}
