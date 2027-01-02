package controller

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/linktest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/rakhsh"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"

	"github.com/gin-gonic/gin"
)

type TunnelController struct {
	tunnelService service.TunnelService
	speedtest     speedtestRunner
	linkTest      linkTester
}

// linkTester is the two-server connection test as the controller sees it.
type linkTester interface {
	State() linktest.LinkTestState
	StartResponder(engine, host string, port int) error
	StopResponder()
	StartTest(link string, methods []linktest.LinkTestMethod, speed bool) error
	StopTest()
}

func NewTunnelController(g *gin.RouterGroup) *TunnelController {
	a := &TunnelController{speedtest: service.NewSpeedtestService(), linkTest: service.NewLinkTestService()}
	a.initRouter(g)
	return a
}

func (a *TunnelController) initRouter(g *gin.RouterGroup) {
	g.GET("/list", a.list)
	g.GET("/reverse", a.reverse)
	g.GET("/link/:id", a.link)
	g.GET("/status/:id", a.status)
	g.GET("/engine", a.engine)
	g.GET("/engine/routes", a.engineRoutes)
	g.GET("/options", a.options)
	g.GET("/engines", a.engines)
	g.GET("/dalan/ports", a.dalanPorts)
	g.GET("/dalan/test/:id", a.dalanTest)
	g.GET("/speedtest/status/:id", a.speedtestStatus)
	g.GET("/speedtest/history/:id", a.speedtestHistory)
	g.GET("/speedtest/overview", a.speedtestOverview)
	g.GET("/reverse/speedtest/status", a.speedtestStatus)
	g.GET("/reverse/speedtest/history", a.speedtestHistory)
	g.GET("/linktest", a.linkTestState)

	a.initDNSRouter(g)
	g.GET("/direct/:id", a.directForm)

	g.POST("/direct/:id", a.directSave)
	g.POST("/direct/:id/check", a.directCheck)
	g.POST("/direct/:id/off", a.directOff)
	g.POST("/add", a.add)
	g.POST("/import", a.importLink)
	g.POST("/engine/install", a.installEngine)
	g.POST("/engine/control", a.controlEngine)
	g.POST("/engine/update", a.updateEngine)
	g.POST("/engine/release", a.engineRelease)
	g.POST("/engine/releases", a.engineReleases)
	g.POST("/update/:id", a.update)
	g.POST("/setEnable/:id", a.setEnable)
	g.POST("/check/:id", a.check)
	g.POST("/dalan/test/:id", a.dalanTestStart)
	g.POST("/del/:id", a.del)
	g.POST("/dial", a.dial)
	g.POST("/routetest", a.routeTest)
	g.POST("/speedtest/start/:id", a.speedtestStart)
	g.POST("/speedtest/stop/:id", a.speedtestStop)
	g.POST("/reverse/speedtest/start", a.speedtestStart)
	g.POST("/reverse/speedtest/stop", a.speedtestStop)
	g.POST("/linktest/responder/start", a.linkTestResponderStart)
	g.POST("/linktest/responder/stop", a.linkTestResponderStop)
	g.POST("/linktest/run", a.linkTestRun)
	g.POST("/linktest/stop", a.linkTestStop)
}

const (
	dialTimeout         = 5 * time.Second
	engineUpdateTimeout = 8 * time.Minute
	// engineReleasesTimeout covers a node reading the list for this server, then this server answering.
	engineReleasesTimeout = time.Minute
)

// dial runs on the node during a route test: it tries each port from this server's side.
func (a *TunnelController) dial(c *gin.Context) {
	var req struct {
		Host  string `json:"host"`
		Ports []int  `json:"ports"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.routeTest"), err)
		return
	}
	results, err := tunnel.DialPorts(c.Request.Context(), req.Host, req.Ports, dialTimeout)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.routeTest"), err)
		return
	}
	jsonObj(c, results, nil)
}

func (a *TunnelController) routeTest(c *gin.Context) {
	var req struct {
		NodeId  int    `json:"nodeId"`
		Address string `json:"address"`
		Ports   []int  `json:"ports"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.routeTest"), err)
		return
	}
	results, err := a.tunnelService.RouteTest(req.NodeId, req.Address, req.Ports)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.routeTest"), err)
		return
	}
	jsonObj(c, results, nil)
}

func (a *TunnelController) list(c *gin.Context) {
	tunnels, err := a.tunnelService.ListWithTraffic()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.list"), err)
		return
	}
	jsonObj(c, tunnels, nil)
}

// reverse lists the reverse tunnels made with VLESS configs, which are changed where the config is.
func (a *TunnelController) reverse(c *gin.Context) {
	list, err := a.tunnelService.ConfigReverseTunnels()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.list"), err)
		return
	}
	jsonObj(c, list, nil)
}

func (a *TunnelController) link(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.link"), err)
		return
	}
	link, err := a.tunnelService.SetupLink(id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.link"), err)
		return
	}
	jsonObj(c, link, nil)
}

func (a *TunnelController) add(c *gin.Context) {
	var req struct {
		Name          string   `json:"name"`
		Address       string   `json:"address"`
		Port          int      `json:"port"`
		RouteInbounds []string `json:"routeInbounds"`

		Engine             string         `json:"engine"`
		Transport          string         `json:"transport"`
		FallbackTransports []string       `json:"fallbackTransports"`
		ForwardPorts       []string       `json:"forwardPorts"`
		AcceptUDP          bool           `json:"acceptUdp"`
		Mode               string         `json:"mode"`
		Options            map[string]any `json:"options"`

		NodeId       int    `json:"nodeId"`
		ExitOutbound string `json:"exitOutbound"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.add"), err)
		return
	}
	spec := tunnel.PortalSpec{
		Name: req.Name, Address: req.Address, Port: req.Port,
		Engine: req.Engine, Transport: req.Transport, FallbackTransports: req.FallbackTransports,
		ForwardPorts: req.ForwardPorts, AcceptUDP: req.AcceptUDP, Mode: req.Mode, Options: req.Options,
	}
	var (
		portal *model.ServerTunnel
		err    error
	)
	if req.NodeId > 0 {
		portal, err = a.tunnelService.CreateOnNode(req.NodeId, spec, req.RouteInbounds, req.ExitOutbound)
	} else {
		portal, err = a.tunnelService.CreatePortal(spec, req.RouteInbounds)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.add"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.tunnels.toasts.created"), portal, nil)
}

// options lists every setting of an engine the panel can write (the engine query is backpack or rakhsh,
// backpack by default), for both tunnel modes.
func (a *TunnelController) options(c *gin.Context) {
	switch c.DefaultQuery("engine", model.TunnelEngineBackpack) {
	case model.TunnelEngineBackpack:
		jsonObj(c, backpack.Catalog, nil)
	case model.TunnelEngineRakhsh:
		jsonObj(c, rakhsh.Catalog, nil)
	default:
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.list"), errUnknownEngine)
	}
}

// engines lists the forwarding engines with the transports and settings each offers.
func (a *TunnelController) engines(c *gin.Context) {
	jsonObj(c, forwarder.Catalog(), nil)
}

func (a *TunnelController) update(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.update"), err)
		return
	}
	var edit service.TunnelEdit
	if err := c.ShouldBindJSON(&edit); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.update"), err)
		return
	}
	updated, err := a.tunnelService.Update(id, edit)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.update"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.tunnels.toasts.updated"), updated, nil)
}

func (a *TunnelController) importLink(c *gin.Context) {
	var req struct {
		Link         string `json:"link"`
		ExitOutbound string `json:"exitOutbound"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.import"), err)
		return
	}
	bridge, err := a.tunnelService.Import(req.Link, req.ExitOutbound)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.import"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.tunnels.toasts.imported"), bridge, nil)
}

func (a *TunnelController) setEnable(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.update"), err)
		return
	}
	body := struct {
		Enable bool `json:"enable" form:"enable"`
	}{}
	if err := c.ShouldBind(&body); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.update"), err)
		return
	}
	replyDone(c, "pages.tunnels.toasts.update", "pages.tunnels.toasts.updated", a.tunnelService.SetEnable(id, body.Enable))
}

func (a *TunnelController) del(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.del"), err)
		return
	}
	if c.Query("here") == "true" {
		replyDone(c, "pages.tunnels.toasts.del", "pages.tunnels.toasts.deleted", a.tunnelService.DeleteHere(id))
		return
	}
	replyDone(c, "pages.tunnels.toasts.del", "pages.tunnels.toasts.deleted", a.tunnelService.Delete(id))
}

// replyDone answers an action with the failure key and its reason, or with the key that says it was done:
// the panel toasts a success msg, and the action names ("Delete tunnel") read as requests there.
func replyDone(c *gin.Context, failKey, doneKey string, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, failKey), err)
		return
	}
	jsonMsg(c, I18nWeb(c, doneKey), nil)
}

func (a *TunnelController) check(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	check, err := a.tunnelService.CheckNow(id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	jsonObj(c, check, nil)
}

func (a *TunnelController) dalanTest(c *gin.Context) { dalanTestOf(c, a.tunnelService.DalanTest) }

func (a *TunnelController) dalanTestStart(c *gin.Context) {
	dalanTestOf(c, a.tunnelService.StartDalanTest)
}

func dalanTestOf(c *gin.Context, get func(id int) (*dalan.DalanTest, error)) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	test, err := get(id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	jsonObj(c, test, nil)
}

func (a *TunnelController) status(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	status, err := a.tunnelService.Status(id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.status"), err)
		return
	}
	jsonObj(c, status, nil)
}

var errUnknownEngine = errors.New("the engine query must be backpack or rakhsh")

func (a *TunnelController) engine(c *gin.Context) {
	info, err := a.tunnelService.EngineInfo(c.DefaultQuery("engine", model.TunnelEngineBackpack))
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	jsonObj(c, info, nil)
}

// dalanPorts says which ports a Dalan tunnel could listen on here, for the form.
func (a *TunnelController) dalanPorts(c *gin.Context) {
	except, _ := strconv.Atoi(c.Query("except"))
	ports, err := a.tunnelService.DalanPorts(c.Query("port"), c.Query("udpPorts"), except)
	jsonObj(c, ports, err)
}

func (a *TunnelController) engineRoutes(c *gin.Context) {
	routes, err := (&service.EngineRouteService{}).Choices()
	jsonObj(c, routes, err)
}

func (a *TunnelController) updateEngine(c *gin.Context) {
	var req struct {
		NodeId  int                 `json:"nodeId"`
		Engine  string              `json:"engine"`
		Version string              `json:"version"`
		Route   service.EngineRoute `json:"route"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), engineUpdateTimeout)
	defer cancel()
	if err := a.tunnelService.UpdateEngine(ctx, req.NodeId, req.Engine, req.Version, req.Route); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	info, err := a.tunnelService.EngineInfo(req.Engine)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	jsonObj(c, info, nil)
}

func (a *TunnelController) engineRelease(c *gin.Context) {
	var req struct {
		Engine  string `json:"engine"`
		Version string `json:"version"`
		Offset  int    `json:"offset"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	chunk, err := a.tunnelService.EngineReleaseChunk(req.Engine, req.Version, req.Offset)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.updateEngine"), err)
		return
	}
	jsonObj(c, chunk, nil)
}

func (a *TunnelController) engineReleases(c *gin.Context) {
	var req struct {
		NodeId int                 `json:"nodeId"`
		Engine string              `json:"engine"`
		Route  service.EngineRoute `json:"route"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.engineReleases"), err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), engineReleasesTimeout)
	defer cancel()
	versions, err := a.tunnelService.EngineReleases(ctx, req.NodeId, req.Engine, req.Route)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.engineReleases"), err)
		return
	}
	jsonObj(c, versions, nil)
}

func (a *TunnelController) installEngine(c *gin.Context) {
	var req struct {
		Engine  string              `json:"engine"`
		Version string              `json:"version"`
		Route   service.EngineRoute `json:"route"`
	}
	// The body is optional: an empty one installs BackPack, as before there was a second engine.
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.installEngine"), err)
			return
		}
	}
	jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.installEngine"), a.tunnelService.InstallEngineVersion(req.Engine, req.Version, req.Route))
}

func (a *TunnelController) controlEngine(c *gin.Context) {
	var req struct {
		Engine string `json:"engine"`
		Action string `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.controlEngine"), err)
		return
	}
	if err := a.tunnelService.ControlEngine(req.Engine, req.Action); err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.controlEngine"), err)
		return
	}
	// The key reads as a failure, and the panel toasts any msg; the page says what was done itself.
	jsonMsg(c, "", nil)
}

// speedtestTarget reads what a speed-test route measures: a tunnel by the id in the path, or a reverse
// tunnel made with a config by its tag, which can hold any character and so comes as a query.
func speedtestTarget(c *gin.Context) (service.SpeedtestTarget, bool) {
	raw, isTunnel := c.Params.Get("id")
	if !isTunnel {
		tag := c.Query("tag")
		if tag == "" {
			jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.speedtest"), errors.New("the reverse tag is missing"))
		}
		return service.ReverseSpeedtest(tag), tag != ""
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.speedtest"), errors.New("invalid tunnel id"))
		return "", false
	}
	return service.TunnelSpeedtest(id), true
}

func (a *TunnelController) speedtestStart(c *gin.Context) {
	if target, ok := speedtestTarget(c); ok {
		startSpeedtest(c, a.speedtest, target)
	}
}

func (a *TunnelController) speedtestStop(c *gin.Context) {
	if target, ok := speedtestTarget(c); ok {
		a.speedtest.Stop(target)
		jsonObj(c, nil, nil)
	}
}

func (a *TunnelController) speedtestStatus(c *gin.Context) {
	if target, ok := speedtestTarget(c); ok {
		jsonObj(c, a.speedtest.Status(target), nil)
	}
}

func (a *TunnelController) speedtestHistory(c *gin.Context) {
	if target, ok := speedtestTarget(c); ok {
		history, err := a.speedtest.History(target)
		jsonObj(c, history, err)
	}
}

func (a *TunnelController) speedtestOverview(c *gin.Context) {
	list, err := a.speedtest.Overview()
	jsonObj(c, list, err)
}
