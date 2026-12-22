//go:build unit

package templateutils

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoadLocalFileContent(t *testing.T) {
	t.Run("falls back to the embedded default template", func(t *testing.T) {
		got, err := LoadLocalFileContent("templates/folder-list.tpl")
		assert.NoError(t, err)
		assert.Contains(t, got, "application/json")
	})

	t.Run("prefers the file on disk", func(t *testing.T) {
		path := t.TempDir() + "/custom.tpl"
		assert.NoError(t, os.WriteFile(path, []byte("custom"), 0o600))

		got, err := LoadLocalFileContent(path)
		assert.NoError(t, err)
		assert.Equal(t, "custom", got)
	})

	t.Run("fails for an unknown template", func(t *testing.T) {
		_, err := LoadLocalFileContent("templates/unknown.tpl")
		assert.Error(t, err)

		_, err = LoadLocalFileContent("/nope/custom.tpl")
		assert.Error(t, err)
	})
}
