package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/datasource"
	"smart-alert-aggregator/internal/model"
)

func (h *Handler) ListDatasources(c *gin.Context) {
	list := h.datasources.List()
	c.JSON(http.StatusOK, gin.H{"count": len(list), "datasources": list})
}

func (h *Handler) CreateDatasource(c *gin.Context) {
	var req datasource.CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	src, err := h.datasources.Create(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"datasource": src})
}

func (h *Handler) UpdateDatasource(c *gin.Context) {
	var req datasource.UpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	src, err := h.datasources.Update(c.Param("id"), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"datasource": src})
}

func (h *Handler) DeleteDatasource(c *gin.Context) {
	if err := h.datasources.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handler) TestDatasource(c *gin.Context) {
	result, err := h.datasources.Test(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) ProbeDatasource(c *gin.Context) {
	var req datasource.CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	src := model.Datasource{
		Name: req.Name, URL: req.URL,
		Username: req.Username, Password: req.Password, Enabled: true,
	}
	result, err := datasource.TestSource(src)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

// ListDatasourceMetrics returns Prometheus metric names (__name__ values).
func (h *Handler) ListDatasourceMetrics(c *gin.Context) {
	src, ok := h.datasources.GetFull(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "数据源不存在"})
		return
	}
	if !src.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "数据源已停用"})
		return
	}
	label := strings.TrimSpace(c.Query("label"))
	if label == "" {
		label = "__name__"
	}
	values, err := datasource.NewClient(src).LabelValues(label)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(values), "values": values})
}
