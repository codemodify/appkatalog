package pack

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// Sign signs a build, dir being out/<version>: the release record
// (purpose release) and the app record (purpose app), each as the bytes
// written, into release.sig.json and app.sig.json ({key, sig}). The
// records and every file they name are checked first.
func Sign(dir string, secret sign.Secret) error {
	ctx := context.Background()
	fsys, err := disk.Open(dir)
	if err != nil {
		return err
	}
	defer fsys.Close()
	if err := checkBuilt(ctx, fsys); err != nil {
		return err
	}
	for _, each := range []struct{ record, signature, purpose string }{
		{ReleaseFile, ReleaseSigFile, sign.Release},
		{AppFile, AppSigFile, sign.App},
	} {
		data, err := vfs.ReadFile(ctx, fsys, each.record, vfs.Limit(format.MaxManifest))
		if err != nil {
			return err
		}
		signature, err := sign.Sign(secret, each.purpose, data)
		if err != nil {
			return fmt.Errorf("%s: %w", each.record, err)
		}
		encoded, err := format.Encode(signature)
		if err != nil {
			return err
		}
		if err := vfs.WriteFile(ctx, fsys, each.signature, encoded, vfs.Mode(0o644)); err != nil {
			return err
		}
	}
	return nil
}

// readSignature reads a {key, sig} file.
func readSignature(ctx context.Context, fsys vfs.FS, name string) (sign.Signature, error) {
	var signature sign.Signature
	data, err := vfs.ReadFile(ctx, fsys, name, vfs.Limit(64<<10))
	if err != nil {
		return signature, err
	}
	if err := format.Decode(name, data, &signature); err != nil {
		return signature, err
	}
	return signature, format.CheckKeyID(name+".key", signature.Key)
}

// verifyBy checks signature over signed by the one of keys it names.
func verifyBy(keys []sign.Public, purpose string, signed []byte, signature sign.Signature) (sign.Public, error) {
	for _, key := range keys {
		if key.ID == signature.Key {
			return key, sign.Verify(key, purpose, signed, signature)
		}
	}
	return sign.Public{}, fmt.Errorf("%w: signed by %s, which is none of the keys given", sign.ErrSignature, signature.Key)
}

// Verify checks a build, dir being out/<version>: both signatures, each
// by one of keys, and every file's size and SHA-256.
func Verify(dir string, keys []sign.Public) error {
	ctx := context.Background()
	fsys, err := disk.Open(dir)
	if err != nil {
		return err
	}
	defer fsys.Close()
	if _, err := verifyBuilt(ctx, fsys, keys); err != nil {
		return err
	}
	return nil
}

// signedBuild is a build read and verified.
type signedBuild struct {
	app              format.AppRecord
	release          format.Release
	appData          []byte
	releaseData      []byte
	appSignature     sign.Signature
	releaseSignature sign.Signature
}

// readBuilt reads a signed build without verifying its signatures.
func readBuilt(ctx context.Context, fsys vfs.FS) (signedBuild, error) {
	var result signedBuild
	var err error
	if result.app, result.release, err = readRecords(ctx, fsys); err != nil {
		return result, err
	}
	if result.appData, err = vfs.ReadFile(ctx, fsys, AppFile, vfs.Limit(format.MaxManifest)); err != nil {
		return result, err
	}
	if result.releaseData, err = vfs.ReadFile(ctx, fsys, ReleaseFile, vfs.Limit(format.MaxManifest)); err != nil {
		return result, err
	}
	if result.releaseSignature, err = readSignature(ctx, fsys, ReleaseSigFile); err != nil {
		return result, fmt.Errorf("%w (not signed? appkatalog-packager sign)", err)
	}
	if result.appSignature, err = readSignature(ctx, fsys, AppSigFile); err != nil {
		return result, fmt.Errorf("%w (not signed? appkatalog-packager sign)", err)
	}
	return result, nil
}

// verifyBuilt reads a build and checks its signatures by keys and its
// files.
func verifyBuilt(ctx context.Context, fsys vfs.FS, keys []sign.Public) (signedBuild, error) {
	result, err := readBuilt(ctx, fsys)
	if err != nil {
		return result, err
	}
	if _, err := verifyBy(keys, sign.Release, result.releaseData, result.releaseSignature); err != nil {
		return result, fmt.Errorf("%s: %w", ReleaseFile, err)
	}
	if _, err := verifyBy(keys, sign.App, result.appData, result.appSignature); err != nil {
		return result, fmt.Errorf("%s: %w", AppFile, err)
	}
	return result, checkFiles(ctx, fsys, result.release)
}

// ProofFile is a publisher's proof file (spec 3.2) naming keys, each
// added at added: what the publisher puts at its proof location. name and
// url are optional.
func ProofFile(publisher string, name format.Text, url string, keys []sign.Public, added time.Time) ([]byte, error) {
	if err := format.CheckPublisherID(publisher); err != nil {
		return nil, err
	}
	if err := format.CheckText("name", name, 64, false); err != nil {
		return nil, err
	}
	if url != "" {
		if _, err := format.ResolveURL("url", url, format.URLContext{}, false); err != nil {
			return nil, err
		}
	}
	if len(keys) == 0 {
		return nil, refuse("keys", "a proof file names a key at least")
	}
	proof := format.Proof{Kind: format.KindProof, Schema: format.Schema, Publisher: publisher, Name: name, URL: url,
		Keys: []format.ProofKey{}, Rotations: []format.SignedDoc{}, Revoked: []format.RevokedOwn{}}
	for _, key := range keys {
		proof.Keys = append(proof.Keys, format.ProofKey{ID: key.ID, Public: sign.FormatPublic(key.Key), Added: added.UTC().Truncate(time.Second).Format(time.RFC3339)})
	}
	data, err := format.Encode(proof)
	if err != nil {
		return nil, err
	}
	if _, err := format.ParseProof(data, publisher); err != nil {
		return nil, err
	}
	return data, nil
}

// ProofAlso changes the further places a proof file lists (spec 3.2a):
// each of add appended (one listed already stays where it is), each of
// drop taken out; the file is checked again and returned with its
// publisher.
func ProofAlso(data []byte, add, drop []string) ([]byte, format.Proof, error) {
	var head struct {
		Publisher string `json:"publisher"`
	}
	if err := format.Decode("proof", data, &head); err != nil {
		return nil, format.Proof{}, err
	}
	proof, err := format.ParseProof(data, head.Publisher)
	if err != nil {
		return nil, proof, err
	}
	for _, place := range drop {
		if !slices.Contains(proof.Also, place) {
			return nil, proof, refuse("also", "%s is not listed", place)
		}
		proof.Also = slices.DeleteFunc(proof.Also, func(listed string) bool { return listed == place })
	}
	for _, place := range add {
		if !slices.Contains(proof.Also, place) {
			proof.Also = append(proof.Also, place)
		}
	}
	if len(proof.Also) == 0 {
		proof.Also = nil
	}
	out, err := format.Encode(proof)
	if err != nil {
		return nil, proof, err
	}
	if proof, err = format.ParseProof(out, head.Publisher); err != nil {
		return nil, proof, err
	}
	return out, proof, nil
}

// ProofLocations are where a proof file is published: its publisher's
// proof location first, then each further place's (spec 3.1, 3.2a), each
// with the place it is for.
func ProofLocations(proof format.Proof) [][2]string {
	var locations [][2]string
	for _, place := range append([]string{proof.Publisher}, proof.Also...) {
		if location, err := format.ProofURL(place); err == nil {
			locations = append(locations, [2]string{place, location})
		}
	}
	return locations
}

// Rotation is a rotation statement (spec 3.3): the publisher moves from
// one key to another, signed by the old one (purpose rotation), for the
// proof file's rotations.
func Rotation(publisher string, from, to sign.Secret, at time.Time) (format.SignedDoc, error) {
	if err := format.CheckPublisherID(publisher); err != nil {
		return format.SignedDoc{}, err
	}
	if from.ID == to.ID {
		return format.SignedDoc{}, refuse("rotation", "the old key and the new key are one")
	}
	body := format.RotationBody{Kind: format.KindRotation, Publisher: publisher, From: from.ID, To: to.ID,
		ToPublic: sign.FormatPublic(to.Public().Key), At: at.UTC().Truncate(time.Second).Format(time.RFC3339)}
	signed, signature, err := sign.SignValue(from, sign.Rotation, body)
	if err != nil {
		return format.SignedDoc{}, err
	}
	doc := format.SignedDoc{Signed: signed, Signature: signature}
	if _, err := format.ParseRotation(doc, publisher); err != nil {
		return doc, err
	}
	return doc, nil
}
