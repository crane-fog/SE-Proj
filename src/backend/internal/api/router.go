package api

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/gin-gonic/gin"
	"simple-ops/internal/platform"
)

//go:embed all:static
var web embed.FS

func New(store *platform.Store) http.Handler {
	engine := gin.New()
	engine.Use(gin.Recovery())
	_ = engine.SetTrustedProxies(nil)
	engine.GET("/healthz", func(c *gin.Context) {
		if err := store.PingContext(c.Request.Context()); err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
	})

	assets, err := fs.Sub(web, "static/assets")
	if err != nil {
		panic(err)
	}
	engine.StaticFS("/assets", http.FS(assets))
	page, err := web.ReadFile("static/index.html")
	if err != nil {
		panic(err)
	}
	engine.GET("/", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", page)
	})
	return engine
}
