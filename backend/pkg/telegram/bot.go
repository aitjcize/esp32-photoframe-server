package telegram

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	tele "gopkg.in/telebot.v3"
	"gorm.io/gorm"
)

type SettingsProvider interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

type Pusher interface {
	PushToHost(ctx context.Context, device *model.Device, imagePath string, extraOpts map[string]string) error
}

// apiURL is the Bot API server; empty means telebot's default
// (api.telegram.org). A var so tests can point the bot at a fake server.
var apiURL string

type Bot struct {
	b        *tele.Bot
	db       *gorm.DB
	dataDir  string
	settings SettingsProvider
	pusher   Pusher
	access   *chatAccess
}

func NewBot(token string, db *gorm.DB, dataDir string, settings SettingsProvider, pusher Pusher) (*Bot, error) {
	pref := tele.Settings{
		URL:    apiURL,
		Token:  token,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
	}

	b, err := tele.NewBot(pref)
	if err != nil {
		return nil, err
	}

	bot := &Bot{
		b:        b,
		db:       db,
		dataDir:  dataDir,
		settings: settings,
		pusher:   pusher,
		access:   newChatAccess(settings),
	}
	bot.registerHandlers()

	return bot, nil
}

func (bot *Bot) Start() {
	log.Println("Telegram bot started")
	go bot.b.Start()
}

func (bot *Bot) Stop() {
	bot.b.Stop()
}

func (bot *Bot) registerHandlers() {
	bot.b.Handle("/start", func(c tele.Context) error {
		allowed, claimed := bot.access.admit(c.Chat().ID)
		switch {
		case claimed:
			log.Printf("Telegram: chat %d claimed the bot (the first to write to it)", c.Chat().ID)
			return c.Send(fmt.Sprintf("This chat (ID %d) can now send photos to the gallery. "+
				"Other chats can be allowed in the gallery's Telegram settings.", c.Chat().ID))
		case allowed:
			return c.Send("Hello! Send me a photo to add it to the gallery.")
		default:
			return c.Send(refusal(c.Chat().ID))
		}
	})

	bot.b.Handle(tele.OnPhoto, bot.handlePhoto)
}

// refusal tells a chat that isn't allowed how the owner can allow it.
func refusal(chatID int64) string {
	return fmt.Sprintf("This bot only takes photos from its owner's chats. To allow this one, "+
		"add its chat ID %d under the gallery's Telegram settings.", chatID)
}

func (bot *Bot) handlePhoto(c tele.Context) error {
	chatID := c.Chat().ID
	allowed, claimed := bot.access.admit(chatID)
	if !allowed {
		log.Printf("Telegram: refused a photo from chat %d (not an allowed chat)", chatID)
		return c.Send(refusal(chatID))
	}
	if claimed {
		log.Printf("Telegram: chat %d claimed the bot (the first to write to it)", chatID)
	}
	if !bot.access.takePhoto(chatID) {
		return c.Send(fmt.Sprintf("That's %d photos in the last hour; try again later.", photosPerChatPerHour))
	}
	photo := c.Message().Photo

	galleryDir := filepath.Join(bot.dataDir, "photos", "gallery")
	if err := os.MkdirAll(galleryDir, 0755); err != nil {
		return c.Send("Failed to create gallery directory.")
	}

	destPath := filepath.Join(galleryDir, fmt.Sprintf("telegram_%d.jpg", time.Now().UnixNano()))

	if err := bot.b.Download(&photo.File, destPath); err != nil {
		return c.Send("Failed to download photo: " + err.Error())
	}

	width, height, orientation := decodeDimensions(destPath)

	img := model.Image{
		FilePath:    destPath,
		Source:      model.SourceGallery,
		UserID:      1,
		Status:      "pending",
		CreatedAt:   time.Now(),
		Caption:     c.Message().Caption,
		Width:       width,
		Height:      height,
		Orientation: orientation,
	}
	if err := bot.db.Create(&img).Error; err != nil {
		os.Remove(destPath)
		return c.Send("Failed to save photo: " + err.Error())
	}
	// File the photo under the gallery album chosen in Settings, if any. A
	// stale setting (album deleted) leaves the photo unfiled rather than
	// failing the upload.
	if albumStr, _ := bot.settings.Get("telegram_album_id"); albumStr != "" {
		if albumID, err := strconv.Atoi(albumStr); err == nil && albumID > 0 {
			var n int64
			bot.db.Model(&model.Album{}).Where("id = ? AND source = ?", albumID, model.SourceGallery).Count(&n)
			if n == 1 {
				if err := bot.db.Create(&model.ImageAlbumMembership{ImageID: img.ID, AlbumID: uint(albumID)}).Error; err != nil {
					log.Printf("telegram: file photo %d under album %d: %v", img.ID, albumID, err)
				}
			}
		}
	}

	pushEnabled, _ := bot.settings.Get("telegram_push_enabled")
	targetDeviceIDStr, _ := bot.settings.Get("telegram_target_device_id")

	if pushEnabled == "true" && targetDeviceIDStr != "" {
		statusMsg, err := bot.b.Send(c.Recipient(), "Connecting to devices...")
		if err != nil {
			log.Printf("Failed to send status message: %v", err)
			return err
		}

		targetIDs := strings.Split(targetDeviceIDStr, ",")
		var successDevices []string
		var failDevices []string

		for _, idStr := range targetIDs {
			idStr = strings.TrimSpace(idStr)
			if idStr == "" {
				continue
			}
			// Parsed, not passed through: GORM reads a string condition as SQL
			id, perr := strconv.ParseUint(idStr, 10, 64)
			if perr != nil {
				failDevices = append(failDevices, fmt.Sprintf("ID %q (Offline/Failed)", idStr))
				continue
			}

			var device model.Device
			if err := bot.db.First(&device, id).Error; err != nil {
				log.Printf("Failed to find target device (ID: %d): %v", id, err)
				failDevices = append(failDevices, fmt.Sprintf("ID %d (Offline/Failed)", id))
				continue
			}

			err = bot.pusher.PushToHost(context.Background(), &device, destPath, nil)
			if err != nil {
				log.Printf("Failed to push to device %s: %v", device.Name, err)
				reason := "Offline/Failed"
				var asleep *btwake.AsleepError
				var refused *photoframe.StatusError
				if errors.As(err, &asleep) {
					reason = asleep.Error()
				} else if errors.As(err, &refused) && refused.Message != "" {
					reason = refused.Message
				}
				failDevices = append(failDevices, fmt.Sprintf("%s (%s)", device.Name, reason))
			} else {
				successDevices = append(successDevices, device.Name)
			}
		}

		var summary strings.Builder
		summary.WriteString("Photo added to gallery!\n")

		if len(successDevices) > 0 {
			for _, name := range successDevices {
				summary.WriteString(fmt.Sprintf("✅ %s\n", name))
			}
		}

		if len(failDevices) > 0 {
			for _, name := range failDevices {
				summary.WriteString(fmt.Sprintf("❌ %s\n", name))
			}
		}

		msg := summary.String()

		_, editErr := bot.b.Edit(statusMsg, msg)
		if editErr != nil {
			return c.Send(msg)
		}
		return nil
	}

	return c.Send("Photo added to gallery! It will show up next time the device awakes.")
}

func decodeDimensions(path string) (int, int, string) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, "landscape"
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, "landscape"
	}
	orientation := "landscape"
	if cfg.Height > cfg.Width {
		orientation = "portrait"
	}
	return cfg.Width, cfg.Height, orientation
}
