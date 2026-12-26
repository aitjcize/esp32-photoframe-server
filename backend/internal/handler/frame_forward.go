package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

// Codes of a 502 for a request that got no answer from the frame. After
// unreachable it can be sent again: the frame has not seen it, or not done it.
const (
	frameUnreachableCode = "frame_unreachable"
	frameNoAnswerCode    = "frame_no_answer"
)

const maxFrameConfigBody = 1 << 20

// ForwardToFrame passes a request on to the frame's own API and answers what
// the frame does, for the owner's app away from the frame's network. The
// frame's 401 becomes a 409, see frameAuthRequiredCode.
// ANY /api/devices/:id/frame/api/...
func (h *DeviceHandler) ForwardToFrame(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	r := c.Request()
	_, target, _ := strings.Cut(r.URL.Path, "/frame/")
	target = "/" + target
	if !strings.HasPrefix(target, "/api/") || path.Clean(target) != target {
		return respondError(c, http.StatusNotFound, "not a path of the frame's API")
	}
	if r.ContentLength < 0 {
		return respondError(c, http.StatusLengthRequired, "the frame needs the length of what it is sent")
	}
	if target == "/api/config" && (r.Method == http.MethodPatch || r.Method == http.MethodPost) {
		if done, err := h.forwardedPassword(c, uint(id)); done {
			return err
		}
	}

	// Read in full first: a slow phone must not keep the frame busy, nor hold
	// its password in place, which other requests may be waiting on
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "the request was cut short")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	client, hold, err := service.FrameForwarder(h.db, uint(id))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return respondError(c, http.StatusNotFound, "device not found")
		}
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	release := sync.OnceFunc(hold)
	defer release()
	if client.Host() == "" {
		return respondError(c, http.StatusBadRequest, "This device has no host, so the server cannot reach the frame.")
	}

	var answered error
	client.Forward(c.Response(), r, target, func(resp *http.Response) error {
		release() // It has looked at the password
		if resp.StatusCode == http.StatusUnauthorized {
			return &photoframe.StatusError{StatusCode: resp.StatusCode}
		}
		return nil
	}, func(err error) {
		if done, rerr := respondFrameAuthError(c, err, "pass this on"); done {
			answered = rerr
			return
		}
		log.Printf("Frame %d did not answer %s %s: %v", id, r.Method, target, err)
		msg, code := "The frame stopped answering.", frameNoAnswerCode
		if errors.Is(err, photoframe.ErrNotConnected) {
			msg, code = "The server can't reach the frame either.", frameUnreachableCode
		}
		answered = c.JSON(http.StatusBadGateway, map[string]string{"error": msg, "code": code})
	})
	return answered
}

// forwardedPassword handles a change of the frame's own password, which this
// server must learn too, and reports whether the request was one.
func (h *DeviceHandler) forwardedPassword(c echo.Context, id uint) (bool, error) {
	r := c.Request()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxFrameConfigBody+1))
	if err != nil {
		return true, respondError(c, http.StatusBadRequest, "invalid request")
	}
	if len(body) > maxFrameConfigBody {
		return true, respondError(c, http.StatusRequestEntityTooLarge, "too many settings")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var config map[string]json.RawMessage
	if json.Unmarshal(body, &config) != nil {
		return false, nil // The frame says what is wrong with it
	}
	var raw json.RawMessage
	for name, value := range config {
		// The firmware reads names in any case
		if strings.EqualFold(name, "http_password") {
			raw = value
		}
	}
	if raw == nil {
		return false, nil
	}
	var password *string
	if json.Unmarshal(raw, &password) != nil || password == nil || len(config) != 1 {
		return true, respondError(c, http.StatusBadRequest, "change the frame's password by itself")
	}
	if err := photoframe.ValidateHTTPPassword(*password); err != nil {
		return true, respondError(c, http.StatusBadRequest, err.Error())
	}
	if _, err := h.deviceService.ChangeFramePassword(id, *password, ""); err != nil {
		var fpe *service.FramePasswordError
		if errors.As(err, &fpe) {
			_, msg := framePasswordErrorResponse(fpe)
			switch fpe.Kind {
			case service.FrameUnreachable:
				return true, c.JSON(http.StatusBadGateway, map[string]string{"error": msg, "code": frameUnreachableCode})
			case service.FrameWrongPassword:
				return true, respondFrameAuthRequired(c, msg)
			}
		}
		return true, respondFramePasswordError(c, err)
	}
	return true, c.JSON(http.StatusOK, map[string]string{"status": "success"})
}
