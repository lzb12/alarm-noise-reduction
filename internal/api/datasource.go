package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/datasource"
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
	src := datasource.Source{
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
