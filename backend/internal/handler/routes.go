package handler

import (
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/middleware"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/labstack/echo/v4"
	echoMiddleware "github.com/labstack/echo/v4/middleware"
)

// Routes holds the handlers the server's API routes dispatch to.
type Routes struct {
	Settings    *Handler
	Auth        *AuthHandler
	Devices     *DeviceHandler
	Images      *ImageHandler
	Gallery     *GalleryHandler
	Connections *ConnectionsHandler
	Google      *GoogleHandler
	AI          *AIHandler
	Pages       *PagesHandler
	Widgets     *WidgetsHandler
}

// RegisterRoutes mounts the API, frame and OAuth routes on e, each behind the
// authentication it needs. Static files are mounted by the caller.
func RegisterRoutes(e *echo.Echo, auth *service.AuthService, r Routes) {
	// Auth Middleware: login sessions for the API, and frames' device tokens
	// only on the routes a frame uses
	authMiddleware := middleware.JWTMiddleware(auth)
	deviceMiddleware := middleware.DeviceMiddleware(auth)

	// Public Auth Routes
	apiAuth := e.Group("/api/auth")
	apiAuth.POST("/login", r.Auth.Login)
	apiAuth.POST("/register", r.Auth.Register)
	apiAuth.GET("/status", r.Auth.GetStatus)

	// Auth Management (Tokens) - Protected
	// We attach these to protectedApi below, but conceptually they are auth related

	// Public Health Check
	e.GET("/api/status", r.Settings.HealthCheck)
	// Public Serve Thumbnail/Image (Actually Request says image endpoint SHOULD be protected)
	// The user requested /image/:source to be protected.
	// We need to support ?token= or Authorization header.

	// Image Route (Protected)
	e.GET("/image/:source", r.Images.ServeImage, deviceMiddleware)
	// Unified endpoint: source resolved server-side from the device.
	e.GET("/image", r.Images.ServeImage, deviceMiddleware)

	// The thumbnail of the image just served, named in its X-Thumbnail-URL.
	// The frame fetches it with its token (firmware v2.9.0 and later); the
	// ids are timestamps, so without one anyone could fetch what a frame
	// shows.
	e.GET("/served-image-thumbnail/:id", r.Images.GetServedImageThumbnail, deviceMiddleware)

	// Device Config Sync (Protected - device token or session auth)
	e.POST("/api/device-config/sync", r.Images.SyncDeviceConfig, deviceMiddleware)

	// A frame tells that it is up or goes to sleep: open, as one that shows no
	// pictures from here has no token, and nothing else depends on it
	e.POST(service.FrameStatusRoute, r.Images.ReportStatus, echoMiddleware.BodyLimit("4K"), middleware.OptionalToken(auth))

	// Protected API Routes
	// 1. Protected API Group
	protectedApi := e.Group("/api", authMiddleware)
	protectedApi.GET("/settings", r.Settings.GetSettings)
	protectedApi.POST("/settings", r.Settings.UpdateSettings)
	protectedApi.POST("/home-assistant/check", r.Settings.CheckHomeAssistant)

	// Device Management (Protected)
	protectedApi.GET("/devices", r.Devices.ListDevices)
	protectedApi.POST("/devices", r.Devices.AddDevice)
	protectedApi.PUT("/devices/:id", r.Devices.UpdateDevice)
	protectedApi.PUT("/devices/:id/http-password", r.Devices.SetHTTPPassword)
	protectedApi.POST("/devices/:id/frame-password", r.Devices.ChangeFramePassword)
	protectedApi.DELETE("/devices/:id", r.Devices.DeleteDevice)
	protectedApi.GET("/devices/:id/picture", r.Devices.GetDevicePicture)
	protectedApi.GET("/devices/:id/photo", r.Devices.GetDevicePhoto)
	protectedApi.POST("/devices/:id/push", r.Devices.PushToDevice)
	protectedApi.POST("/devices/:id/wake", r.Devices.WakeDevice)
	protectedApi.Any("/devices/:id/frame/*", r.Devices.ForwardToFrame)
	protectedApi.POST("/devices/:id/refresh", r.Devices.RefreshDevice)
	protectedApi.GET("/devices/:id/ota/channel", r.Devices.OTAChannel)
	protectedApi.PUT("/devices/:id/ota/channel", r.Devices.OTAChannel)
	protectedApi.DELETE("/devices/:id/ota/channel", r.Devices.OTAChannel)
	protectedApi.GET("/devices/:id/config", r.Images.GetDeviceConfig)
	protectedApi.PUT("/devices/:id/config", r.Images.UpdateDeviceConfig)
	protectedApi.GET("/devices/:id/albums", r.Devices.GetDeviceAlbums)
	protectedApi.PUT("/devices/:id/albums", r.Devices.UpdateDeviceAlbums)
	protectedApi.PUT("/devices/:id/schedules/:sid", r.Devices.UpdateScheduleBinding)
	protectedApi.GET("/devices/:id/schedules/:sid/albums", r.Devices.GetScheduleAlbums)
	protectedApi.PUT("/devices/:id/schedules/:sid/albums", r.Devices.UpdateScheduleAlbums)

	// Pages of widgets
	protectedApi.DELETE("/pages/:id", r.Pages.Delete)
	// Widgets people add. No key of an agent reaches these.
	protectedApi.POST("/widgets/look", r.Widgets.Look)
	protectedApi.POST("/widgets/:author/:name/copy", r.Widgets.Copy)
	protectedApi.GET("/widgets/:author/:name/pictures", r.Widgets.Pictures)
	protectedApi.GET("/widgets/:author/:name/update", r.Widgets.Update)
	protectedApi.DELETE("/widgets/:author/:name", r.Widgets.Remove)
	// What a key to make widgets with can do, and all it can do
	widgetsMiddleware := middleware.WidgetsMiddleware(auth)
	e.GET("/api/widgets/installed", r.Widgets.List, widgetsMiddleware)
	e.POST("/api/widgets/try", r.Widgets.Try, widgetsMiddleware)
	e.POST("/api/widgets/install", r.Widgets.Install, widgetsMiddleware)
	e.GET("/api/widgets/:author/:name/zip", r.Widgets.Zip, widgetsMiddleware)
	// What a key to build pages with can do, and all it can do
	pagesMiddleware := middleware.PagesMiddleware(auth)
	e.GET("/api/widgets", r.Pages.ListWidgets, pagesMiddleware)
	e.GET("/api/pages", r.Pages.List, pagesMiddleware)
	e.GET("/api/pages/frames", r.Pages.Frames, pagesMiddleware)
	e.POST("/api/pages", r.Pages.Save, pagesMiddleware)
	e.POST("/api/pages/html", r.Pages.Markup, pagesMiddleware)
	e.PUT("/api/pages/:id", r.Pages.Save, pagesMiddleware)
	e.POST("/api/layout-preview", r.Images.LayoutPreview, pagesMiddleware)
	// What one that also puts them on frames can do besides
	framesMiddleware := middleware.FramesMiddleware(auth)
	e.GET("/api/pages/choices", r.Pages.Choices, framesMiddleware)
	e.PUT("/api/pages/:id/frames/:frame", r.Pages.ShowOn, framesMiddleware)
	e.GET("/api/home-assistant/entities", r.Pages.ListEntities, framesMiddleware)
	e.GET("/api/weather/places", r.Images.Places, framesMiddleware)

	// Source albums (persisted), shared by device picker + gallery
	protectedApi.GET("/albums", r.Devices.ListAlbums)

	// Device Tokens (Protected)
	protectedApi.POST("/auth/refresh", r.Auth.Refresh)
	protectedApi.POST("/auth/tokens", r.Auth.GenerateDeviceToken)
	protectedApi.GET("/auth/tokens", r.Auth.ListTokens)
	protectedApi.PUT("/auth/tokens/:id", r.Auth.UpdateTokenDevice)
	protectedApi.DELETE("/auth/tokens/:id", r.Auth.RevokeToken)
	protectedApi.GET("/auth/sessions", r.Auth.ListSessions)
	protectedApi.DELETE("/auth/sessions/:id", r.Auth.RevokeSession)
	protectedApi.POST("/auth/account", r.Auth.UpdateAccount)
	protectedApi.POST("/auth/rotate-secret", r.Auth.RotateJWTSecret)

	protectedApi.POST("/ai/generate", r.AI.Generate)
	protectedApi.POST("/crop-position", r.Images.CropPosition)

	// Gallery (Protected) - Unified
	protectedApi.GET("/gallery/photos", r.Gallery.ListPhotos)
	protectedApi.POST("/gallery/upload", r.Gallery.UploadPhoto)
	protectedApi.GET("/gallery/thumbnail/:id", r.Gallery.GetThumbnail)
	protectedApi.DELETE("/gallery/photos/:id", r.Gallery.DeletePhoto)
	protectedApi.DELETE("/gallery/photos", r.Gallery.DeletePhotos)
	protectedApi.POST("/gallery/photos/delete", r.Gallery.DeleteSelectedPhotos)
	protectedApi.PUT("/gallery/photos/album", r.Gallery.SetPhotosAlbum)
	// Gallery albums (folders inside the local gallery); listed via /albums?source=gallery
	protectedApi.POST("/gallery/albums", r.Gallery.CreateGalleryAlbum)
	protectedApi.PUT("/gallery/albums/:id", r.Gallery.UpdateGalleryAlbum)
	protectedApi.DELETE("/gallery/albums/:id", r.Gallery.DeleteGalleryAlbum)
	protectedApi.PUT("/gallery/photos/:id/album", r.Gallery.SetPhotoAlbum)

	// Connections (Protected): Immich servers, Synology accounts, Google
	// accounts. One generic set of routes keyed by connection id replaces the
	// per-type /synology/*, /immich/* and /google/* families.
	protectedApi.GET("/connections", r.Connections.List)
	protectedApi.POST("/connections", r.Connections.Create)
	protectedApi.GET("/connections/:id", r.Connections.Get)
	protectedApi.PUT("/connections/:id", r.Connections.Update)
	protectedApi.DELETE("/connections/:id", r.Connections.Delete)
	protectedApi.POST("/connections/:id/test", r.Connections.Test)
	protectedApi.GET("/connections/:id/remote-albums", r.Connections.RemoteAlbums)
	protectedApi.GET("/connections/:id/remote-folders", r.Connections.RemoteFolders)
	protectedApi.POST("/connections/:id/sync-albums", r.Connections.SetSyncAlbums)
	protectedApi.POST("/connections/:id/sync", r.Connections.Sync)
	protectedApi.GET("/connections/:id/sync-status", r.Connections.SyncStatus)
	protectedApi.POST("/connections/:id/clear", r.Connections.Clear)
	protectedApi.GET("/connections/:id/count", r.Connections.Count)
	protectedApi.POST("/connections/:id/logout", r.Connections.Logout)
	// Google connections: OAuth consent and the Photos Picker import flow
	protectedApi.GET("/connections/:id/google/login", r.Connections.GoogleLogin)
	protectedApi.GET("/connections/:id/google/picker/session", r.Connections.PickerSession)
	protectedApi.GET("/connections/:id/google/picker/poll/:session", r.Connections.PickerPoll)
	protectedApi.POST("/connections/:id/google/picker/process/:session", r.Connections.PickerProcess)
	protectedApi.GET("/connections/:id/google/picker/progress/:session", r.Connections.PickerProgress)
	// Nextcloud Memories connections: sign in through Nextcloud's Login Flow v2
	protectedApi.POST("/connections/:id/nextcloud/login", r.Connections.NextcloudLogin)
	protectedApi.GET("/connections/:id/nextcloud/login", r.Connections.NextcloudLoginStatus)
	// Google Calendar connections: the account's calendars for the per-frame picker
	protectedApi.GET("/connections/:id/calendars", r.Connections.Calendars)
	// Unsplash / Pexels connections: the search topics (each one a synced album)
	protectedApi.GET("/connections/:id/topics", r.Connections.Topics)
	protectedApi.POST("/connections/:id/topics", r.Connections.SetTopics)

	// Google OAuth callback, shared by every Google Photos and Google Calendar
	// connection (logins start under /connections/:id/google/login)
	e.GET("/api/auth/google/callback", r.Google.Callback)
}
