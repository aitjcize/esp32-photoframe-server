package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/db"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/demo"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/handler"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widgetcmd"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
	"github.com/labstack/echo/v4"
	echoMiddleware "github.com/labstack/echo/v4/middleware"
	"gorm.io/gorm"
)

// migrateDatabase brings the database of an older server up to date.
func migrateDatabase(database *gorm.DB, dbPath string) error {
	before, err := db.Version(database)
	if err != nil {
		return err
	}
	if err := db.Migrate(database, dbPath); err != nil {
		return err
	}
	if before < db.WithSharedPages {
		// Without it, photos come again early: no reason not to start
		if err := service.KeepRounds(database); err != nil {
			log.Printf("Frames start over with their photos: %v", err)
		}
	}
	return nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "widget" {
		os.Exit(widgetcmd.Run(os.Args[2:], os.Stdout, os.Stderr))
	}

	// Initialize Database
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "esp32-photoframe/photoframe.db"
	}

	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "esp32-photoframe/data"
	}

	// Ensure directory exists for dbPath
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		log.Fatalf("Failed to create database directory: %v", err)
	}

	database, err := db.Init(dbPath)
	if err != nil {
		log.Fatal("Failed to initialize database:", err)
	}

	if err := migrateDatabase(database, dbPath); err != nil {
		log.Fatal("Failed to run database migrations:", err)
	}

	demoConfig, err := demo.FromEnv()
	if err == nil && demoConfig != nil {
		err = demoConfig.Prepare(database)
	}
	if err != nil {
		log.Fatal("Failed to set up the demo:", err)
	}

	// Backfill existing API keys with device IDs (matches token Name to Device Name)
	backfillDeviceTokens(database)

	// Static Files (Frontend)
	staticDir := os.Getenv("STATIC_DIR")
	if staticDir == "" {
		staticDir = "./static"
	}

	e, closePages := newApp(database, dbPath, dataDir, staticDir)
	if demoConfig != nil {
		demo.Pictures(database, service.NewFramePictures(dataDir))
		demoConfig.Protect(e, database)
	}

	// Start server
	listenPort := os.Getenv("PORT")
	if listenPort == "" {
		listenPort = "9607"
	}
	// A client must send its request headers within 10 s and the whole request
	// within 5 minutes (a 100 MB upload on a LAN takes seconds), so slow
	// clients can't hold connections open forever (slowloris). No write
	// timeout: images stream to frames on slow links.
	e.Server.ReadHeaderTimeout = 10 * time.Second
	e.Server.ReadTimeout = 5 * time.Minute
	e.Server.IdleTimeout = 2 * time.Minute

	// Stop cleanly on SIGTERM (docker stop, systemd) and Ctrl-C: finish open
	// requests, then close the database. 8 s stays under docker's 10 s default.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sqlDB, err := database.DB()
	if err != nil {
		log.Fatal("Failed to get the database handle:", err)
	}
	if err := runServer(ctx, e, ":"+listenPort, 8*time.Second, sqlDB.Close, closePages); err != nil {
		log.Fatal(err)
	}
	log.Println("Server stopped cleanly")
}

// newApp builds the services on an initialized, migrated database and returns
// the server's router, and what to call once it has stopped. Split from main so
// tests can drive the real routes.
func newApp(database *gorm.DB, dbPath, dataDir, staticDir string) (*echo.Echo, func() error) {
	// Initialize Services
	service.SetThumbnailDir(filepath.Join(dataDir, "thumbnails"))
	settingsService := service.NewSettingsService(database)
	// Resolve the JWT secret: env → persisted setting → freshly generated.
	// A fresh install is secure with no configuration instead of falling back
	// to a hard-coded default.
	jwtSecret := resolveJWTSecret(settingsService)
	authService := service.NewAuthService(database, jwtSecret)

	// Schema is owned by golang-migrate (db/migrations); no AutoMigrate here.

	// The OAuth client with the Calendar scopes; Google Calendar accounts are
	// connections like Google Photos accounts, each with its own token.
	calendarConfigProvider := service.NewCalendarConfigProvider(settingsService)

	// Initialize Processor
	processorService := service.NewProcessorService()
	weatherClient := weather.NewClient()
	// Connection-backed sources (Immich servers, Synology accounts, Google
	// accounts): one service per configured connection, built from the
	// connections table. settingsService supplies the global Google OAuth app
	// credentials, read fresh on every request.
	pickerService := service.NewPickerService(database, dataDir)
	connections := service.NewConnectionManager(database, settingsService, calendarConfigProvider, pickerService)
	connections.Start()
	// Draws what a frame shows next to its photo, with headless Chrome
	painter := widget.NewPainter(dataDir, dbPath)
	pages := service.NewPagePainter(painter, weatherClient, connections, settingsService.HomeAssistantClient)
	// Initialize AI Generation Service
	aiGenerationService := service.NewAIGenerationService(settingsService)
	// Initialize Generative (procedural) Service — fractal / DLA / …
	generativeService := service.NewGenerativeService(database)

	// Image-source registry: every image source — synthetic and library —
	// registers here as its own plugin. The order below mirrors the order
	// of the source dropdown in webapp/src/components/Settings.vue so the
	// two stay easy to scan against each other.
	sourceRegistry := imagesource.NewRegistry()
	sourceRegistry.Register(service.NewGallerySource(database, dataDir))
	sourceRegistry.Register(service.NewImmichSource(database, connections))
	sourceRegistry.Register(service.NewNextcloudSource(database, connections))
	sourceRegistry.Register(service.NewGooglePhotosSource(database, dataDir))
	sourceRegistry.Register(service.NewSynologyPhotosSource(database, connections))
	sourceRegistry.Register(service.NewTopicSourcePlugin(database, model.SourceUnsplash))
	sourceRegistry.Register(service.NewTopicSourcePlugin(database, model.SourcePexels))
	sourceRegistry.Register(service.NewURLProxySource())
	sourceRegistry.Register(service.NewAIGenerationSource(aiGenerationService))
	sourceRegistry.Register(service.NewFractalSource(generativeService))
	sourceRegistry.Register(service.NewDLASource(generativeService))
	pages.UsePhotos(database, sourceRegistry)

	// Ensure dataDir exists
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		log.Fatalf("Failed to create data directory: %v", err)
	}

	cleanupTempThumbnails(dataDir)

	// Widgets people added, next to those that come with the server
	library := widget.OpenLibrary(filepath.Join(dataDir, "widgets"))
	widget.Use(library)

	// Shared, so pushes and the Wake button never signal at the same time
	waker := service.NewFrameWaker(btwake.Waker(settingsService.HomeAssistant, btwake.Wake))

	// Initialize Device Service
	framePictures := service.NewFramePictures(dataDir)
	deviceService := service.NewDeviceService(service.DeviceServiceDeps{
		DB:        database,
		Settings:  settingsService,
		Processor: processorService,
		Pages:     pages,
		Waker:     waker,
		Pictures:  framePictures,
	})
	deviceHandler := handler.NewDeviceHandler(deviceService, connections, database)

	// Initialize Telegram Service
	// Pass deviceService as Pusher
	telegramService := service.NewTelegramService(database, dataDir, settingsService, deviceService)
	// telegramHandler removed as it does not exist
	// Start bot: now deferred to start after config load or handled within service constructor
	// telegramService.StartBot() // Removed auto-start here, service handles it if token exists

	telegramToken, _ := settingsService.Get("telegram_bot_token")
	if telegramToken != "" {
		telegramService.Restart(telegramToken)
	}

	// Initialize Handlers
	h := handler.NewHandler(settingsService, telegramService)
	googleHandler := handler.NewGoogleHandler(connections)
	connh := handler.NewConnectionsHandler(connections)
	// Generic photo-sync endpoints (sync / sync-status / clear / count) shared
	// across the settings-backed sources.
	gh := handler.NewGalleryHandler(database, connections, dataDir)
	ih := handler.NewImageHandler(handler.ImageHandlerDeps{
		Settings:  settingsService,
		Pages:     pages,
		Processor: processorService,
		Sources:   sourceRegistry,
		Weather:   weatherClient,
		Auth:      authService,
		Waker:     waker,
		DB:        database,
		DataDir:   dataDir,
		Pictures:  framePictures,
		Conns:     connections,
	})
	ah := handler.NewAuthHandler(authService, settingsService)

	// Echo instance
	e := echo.New()

	// Middleware. Log ${path} (not ${uri}) so secrets in query strings — e.g.
	// the device ?token= — never end up in access logs.
	e.Use(echoMiddleware.LoggerWithConfig(echoMiddleware.LoggerConfig{
		Format: `{"time":"${time_rfc3339_nano}","remote_ip":"${remote_ip}",` +
			`"method":"${method}","path":"${path}","status":${status},` +
			`"error":"${error}","latency_human":"${latency_human}"}` + "\n",
	}))
	e.Use(echoMiddleware.Recover())
	// Generous for photo uploads, but bounded: nothing buffers a request
	// body without end
	e.Use(echoMiddleware.BodyLimit("100M"))
	e.Use(echoMiddleware.CORSWithConfig(echoMiddleware.CORSConfig{
		AllowOrigins: []string{"http://localhost:5173", "http://homeassistant.local:8123"},
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization},
	}))

	handler.RegisterRoutes(e, authService, handler.Routes{
		Settings:    h,
		Auth:        ah,
		Devices:     deviceHandler,
		Images:      ih,
		Gallery:     gh,
		Connections: connh,
		Google:      googleHandler,
		AI:          handler.NewAIHandler(aiGenerationService),
		Pages:       handler.NewPagesHandler(database, settingsService.HomeAssistantClient, authService, connections),
		Widgets:     handler.NewWidgetsHandler(database, library, service.NewGitHubWidgets(), pages),
	})

	// Static Files (Frontend)
	// 1. Serve specific assets folder
	// This handles /assets/index-....js|css correctly with proper MIME
	// types. The filenames carry content hashes, so they are immutable and
	// may be cached forever.
	assets := e.Group("/assets", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// Only successful responses are immutable -- a cached 404 would
			// wedge the bundle for a year if the asset ever reappears
			c.Response().Before(func() {
				if c.Response().Status < 400 {
					c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
			})
			return next(c)
		}
	})
	assets.Static("/", filepath.Join(staticDir, "assets"))

	// index.html references the hashed assets, so it must be revalidated on
	// every load: without an explicit no-cache, browsers heuristically cache
	// it (10% of time since Last-Modified) and keep loading the previous
	// deploy's bundle.
	serveIndex := func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-cache")
		return c.File(filepath.Join(staticDir, "index.html"))
	}

	// 2. Serve root index.html
	e.GET("/", serveIndex)

	// 3. Serve favicon from the root of the static dir
	e.File("/favicon.svg", filepath.Join(staticDir, "favicon.svg"))

	// 4. SPA Fallback: Any other route not matched (api is already handled) goes to index.html
	e.GET("/*", serveIndex)

	// Chrome's files would stay behind
	return e, func() error { painter.Close(); return nil }
}

func cleanupTempThumbnails(dataDir string) {
	pattern := filepath.Join(dataDir, "thumb_*.jpg")
	files, err := filepath.Glob(pattern)
	if err != nil {
		log.Printf("Failed to list temp thumbnails for cleanup: %v", err)
		return
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			log.Printf("Failed to remove temp thumbnail %s: %v", f, err)
		} else {
			log.Printf("Cleaned up temp thumbnail: %s", f)
		}
	}
}

// backfillDeviceTokens associates existing API keys with devices by matching
// the token name to device names. This is idempotent and handles the migration
// from tokens without device_id to tokens with device_id.
// Ambiguous matches (multiple devices with the same name) are skipped.
// resolveJWTSecret returns the JWT signing secret. Resolution order: env var → persisted setting → a freshly
// generated random secret (persisted). A fresh install is therefore secure with
// no configuration instead of falling back to a hard-coded default.
func resolveJWTSecret(settings *service.SettingsService) string {
	if env := strings.TrimSpace(os.Getenv("JWT_SECRET")); env != "" {
		return env
	}
	if v, err := settings.Get("jwt_secret"); err == nil && v != "" {
		return v
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Fatalf("Failed to generate JWT secret: %v", err)
	}
	secret := hex.EncodeToString(buf)
	if err := settings.Set("jwt_secret", secret); err != nil {
		log.Printf("WARNING: failed to persist generated JWT secret (will regenerate next boot): %v", err)
	} else {
		log.Println("auth: generated and persisted a new random JWT secret")
	}
	return secret
}

func backfillDeviceTokens(database *gorm.DB) {
	var keys []model.APIKey
	database.Where("device_id IS NULL AND scope = ''").Find(&keys)
	for _, key := range keys {
		var devices []model.Device
		database.Where("name = ?", key.Name).Find(&devices)
		if len(devices) == 1 {
			database.Model(&key).Update("device_id", devices[0].ID)
			log.Printf("Backfilled API key %d (%s) with device ID %d", key.ID, key.Name, devices[0].ID)
		} else if len(devices) > 1 {
			log.Printf("Skipping backfill for API key %d (%s): %d devices with the same name", key.ID, key.Name, len(devices))
		}
	}
}
