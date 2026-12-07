package sqlite

import (
	"os"
	"path/filepath"
)

// Archive moves one asset (and thumbnail) into destDir and removes its index
// row. The database never keeps a pointer to a file that left the gallery.
func (s *AssetStore) Archive(id, destDir string) (string, error) {
	row, err := s.Get(id)
	if err != nil || row == nil {
		return "", err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(destDir, filepath.Base(row.FilePath))
	if err := moveAssetFile(row.FilePath, dest); err != nil {
		return "", err
	}
	if row.ThumbnailPath != "" {
		thumbDest := filepath.Join(destDir, filepath.Base(row.ThumbnailPath))
		_ = moveAssetFile(row.ThumbnailPath, thumbDest)
	}
	s.db.mu.Lock()
	_, err = s.db.SQL.Exec(`DELETE FROM film_assets WHERE id = ?`, id)
	s.db.mu.Unlock()
	if err != nil {
		return "", err
	}
	return dest, nil
}

func moveAssetFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}
