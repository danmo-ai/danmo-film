package port

import "context"

// PrevizRunner executes a vendor-neutral blockout renderer. Film owns the
// manifest, validation, assets and guide bindings; the runner only renders.
type PrevizRunner interface {
	RenderPreviz(ctx context.Context, manifestPath, outputDir string) error
}
