package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/config"
)

func (h *Handler) brandPath() string {
	return config.BrandOverlayPath(h.cfg.Mute.StorePath)
}

func (h *Handler) GetBrand(c *gin.Context) {
	b, err := config.LoadBrand(h.brandPath())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, b)
}

func (h *Handler) UpdateBrand(c *gin.Context) {
	var req config.BrandConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "名称不能为空"})
		return
	}
	req = config.NormalizeBrand(req)
	if err := config.ValidateBrand(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := config.SaveBrand(h.brandPath(), req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "brand": req})
}
