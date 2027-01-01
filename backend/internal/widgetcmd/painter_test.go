package widgetcmd

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestServersFiles(t *testing.T) {
	find := func(env map[string]string, there ...string) []string {
		return serversFiles(func(name string) string { return env[name] }, func(name string) (os.FileInfo, error) {
			for _, one := range there {
				if one == name {
					return nil, nil
				}
			}
			if name == "/locked/photoframe.db" {
				return nil, errors.New("permission denied")
			}
			return nil, os.ErrNotExist
		})
	}
	image := map[string]string{"DB_PATH": "/data/photoframe.db", "DATA_DIR": "/data"}
	assert.Equal(t, []string{"/data/photoframe.db", "/data"}, find(image, "/data/photoframe.db", "/data"))
	assert.Empty(t, find(image), "the image without a server's data")
	assert.Equal(t, []string{"esp32-photoframe/photoframe.db"}, find(nil, "esp32-photoframe/photoframe.db"), "where main puts it")
	assert.Equal(t, []string{"/locked/photoframe.db"}, find(map[string]string{"DB_PATH": "/locked/photoframe.db"}), "it is there")
	assert.Empty(t, find(nil))
}
