package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/dnspick"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// DNSController measures public resolvers and chooses the DNS of each server.
type DNSController struct {
	dns service.ServerDNSService
}

func NewDNSController(g *gin.RouterGroup) *DNSController {
	a := &DNSController{}
	g.GET("/list", a.list)
	g.GET("/state", a.state)
	g.POST("/test", a.test)
	g.POST("/choose", a.choose)
	return a
}

func (a *DNSController) list(c *gin.Context) {
	page, err := a.dns.Page()
	jsonObj(c, page, err)
}

func (a *DNSController) state(c *gin.Context) {
	state, err := a.dns.State(c.Request.Context(), c.Query("server"))
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	jsonObj(c, state, nil)
}

func (a *DNSController) test(c *gin.Context) {
	var req struct {
		Server string   `json:"server"`
		Own    []string `json:"own"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	speeds, err := a.dns.Test(c.Request.Context(), req.Server, req.Own)
	if err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	jsonObj(c, speeds, nil)
}

func (a *DNSController) choose(c *gin.Context) {
	var req struct {
		Server string         `json:"server"`
		Choice dnspick.Choice `json:"choice"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	if err := a.dns.Choose(c.Request.Context(), req.Server, req.Choice); err != nil {
		pureJsonMsg(c, http.StatusOK, false, err.Error())
		return
	}
	state, err := a.dns.State(c.Request.Context(), req.Server)
	jsonObj(c, state, err)
}
