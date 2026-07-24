package router

import (
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// mountSPA serves the Vue dist directory from the same Gin server so the
// browser can call /api/* on the same origin (no Nginx reverse proxy needed).
func mountSPA(r *gin.Engine, uiDir string) {
	uiDir = strings.TrimSpace(uiDir)
	if uiDir == "" {
		return
	}
	abs, err := filepath.Abs(uiDir)
	if err != nil {
		log.Printf("ui: resolve %s: %v", uiDir, err)
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		log.Printf("ui: directory %s not found — API only (dev: use Vite on :5173)", abs)
		return
	}
	index := filepath.Join(abs, "index.html")
	if _, err := os.Stat(index); err != nil {
		log.Printf("ui: %s missing index.html — skip SPA mount", abs)
		return
	}

	fileServer := http.FileServer(http.Dir(abs))
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/healthz" {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		clean := path.Clean("/" + strings.TrimPrefix(p, "/"))
		full := filepath.Join(abs, filepath.FromSlash(clean))
		if fi, err := os.Stat(full); err == nil && !fi.IsDir() {
			fileServer.ServeHTTP(c.Writer, c.Request)
			return
		}
		c.File(index)
	})
	log.Printf("ui: serving SPA from %s (same origin as API)", abs)
}
