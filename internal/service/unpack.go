package service

import (
	"context"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/unpack"
)

// unpack unpacks the archive into staging/tree (internal/unpack), its
// refusals the daemon's.
func (thisRef *Service) unpack(ctx context.Context, archive string, file format.File, release format.Release, staging string) (string, error) {
	tree, err := unpack.Archive(ctx, archive, file, release, staging, unpack.Options{
		MaxUnpacked: thisRef.settings.MaxUnpackedMB * 1_000_000, GOOS: thisRef.options.GOOS, GOARCH: thisRef.options.GOARCH})
	if err != nil && unpack.IsRefusal(err) {
		return "", refusal{err}
	}
	return tree, err
}
