package redact

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestURLErrorDropsTheQuery(t *testing.T) {
	client := &http.Client{Timeout: 2 * time.Second}
	_, err := client.Get("http://127.0.0.1:1/webapi/auth.cgi?account=me&passwd=hunter2")
	assert.Contains(t, err.Error(), "hunter2", "net/http quotes the full URL")

	clean := URLError(err)
	assert.NotContains(t, clean.Error(), "hunter2")
	assert.NotContains(t, clean.Error(), "passwd")
	assert.Contains(t, clean.Error(), "http://127.0.0.1:1/webapi/auth.cgi")
	assert.Equal(t, errors.Unwrap(err), errors.Unwrap(clean), "keeps the cause")

	other := errors.New("plain")
	assert.Equal(t, other, URLError(other))
	assert.Nil(t, URLError(nil))
}
