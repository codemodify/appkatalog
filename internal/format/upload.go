package format

import (
	"fmt"

	"github.com/codemodify/appkatalog/internal/sign"
)

// KindUpload is an upload to a store (spec 9.1).
const KindUpload = "appkatalog/upload"

// MaxUpload bounds an upload's body: records only, never files (spec 9.1:
// 1 MiB).
const MaxUpload = 1 << 20

// Upload is what appkatalog-packager publish sends a store: the signed
// upload record and its signature by the publisher key that signs the
// HTTP request too (purpose "upload": the signature is the login).
type Upload struct {
	Signed    Raw            `json:"signed"`
	Signature sign.Signature `json:"signature"`
}

// UploadBody is an upload's signed member: the publisher, the app record
// and the release record as the publisher signed them, the files' URLs
// (the publisher's: the store hosts nothing at first, spec 9.6).
type UploadBody struct {
	Kind      string              `json:"kind"`
	Publisher string              `json:"publisher"`
	App       SignedDoc           `json:"app"`
	Release   SignedDoc           `json:"release"`
	URLs      map[string][]string `json:"urls"`
	Created   string              `json:"created"`
}

// ParseUpload reads an upload and checks its member's shape: the kind,
// the publisher, the records as a manifest holds them (each record's own
// rules, the app's publisher the upload's, the URLs' keys the release's
// files); the signatures are the caller's.
func ParseUpload(data []byte) (Upload, UploadBody, AppRecord, Release, error) {
	var upload Upload
	var body UploadBody
	if len(data) > MaxUpload {
		return upload, body, AppRecord{}, Release{}, invalid("upload", "larger than %d bytes", MaxUpload)
	}
	if err := Decode("upload", data, &upload); err != nil {
		return upload, body, AppRecord{}, Release{}, err
	}
	if err := signedMember("upload.signed", upload.Signed, &body); err != nil {
		return upload, body, AppRecord{}, Release{}, err
	}
	if body.Kind != KindUpload {
		return upload, body, AppRecord{}, Release{}, invalid("upload.kind", "%q, not %q", body.Kind, KindUpload)
	}
	if err := CheckPublisherID(body.Publisher); err != nil {
		return upload, body, AppRecord{}, Release{}, fmt.Errorf("upload.publisher: %w", err)
	}
	if _, err := ParseTime("upload.created", body.Created); err != nil {
		return upload, body, AppRecord{}, Release{}, err
	}
	app, err := ParseAppRecord(body.App.Signed)
	if err != nil {
		return upload, body, app, Release{}, err
	}
	if app.Publisher.ID != body.Publisher {
		return upload, body, app, Release{}, invalid("upload.app", "%s's app record names the publisher %s, not %s", app.ID, app.Publisher.ID, body.Publisher)
	}
	release, err := ParseRelease(body.Release.Signed, app)
	if err != nil {
		return upload, body, app, release, err
	}
	files := map[string]bool{}
	for _, build := range release.Platforms {
		files[build.File.Name] = true
	}
	if release.Media.Icon != nil {
		files[release.Media.Icon.Name] = true
	}
	for _, shot := range release.Media.Screenshots {
		files[shot.File.Name] = true
	}
	for name, urls := range body.URLs {
		if !files[name] {
			return upload, body, app, release, invalid("upload.urls", "%q is not a file of the release", name)
		}
		if len(urls) == 0 || len(urls) > 8 {
			return upload, body, app, release, invalid("upload.urls", "%q: 1 to 8 URLs", name)
		}
	}
	for name := range files {
		if len(body.URLs[name]) == 0 {
			return upload, body, app, release, invalid("upload.urls", "%q has no URL", name)
		}
	}
	return upload, body, app, release, nil
}
