// Package sitecheck says whether well-known services open from a server or through one of its tunnels.
package sitecheck

const (
	CategoryAI     = "ai"
	CategoryMedia  = "media"
	CategorySocial = "social"
	CategoryGames  = "games"
	CategoryTools  = "tools"
	CategoryCustom = "custom"
)

// Site is one service of the list.
type Site struct {
	Id       string `json:"id" example:"chatgpt"`
	Name     string `json:"name" example:"ChatGPT"`
	Category string `json:"category" example:"ai"`

	// targets are asked in order: "https://…" or "host:port". The first is the service itself, the rest are
	// hosts its app needs.
	targets []string
	// refusals are texts in the answer or its redirect that mean the country is not served.
	refusals []string
	// anyAnswer marks a service that turns programs away with 403 wherever they ask from.
	anyAnswer bool
	// anyProtocol marks an address that need not be a web page, such as a game server on a port of its own.
	anyProtocol bool
}

// Catalog is the list the panel tests, in the order it is shown.
var Catalog = []Site{
	{Id: "chatgpt", Name: "ChatGPT", Category: CategoryAI, targets: []string{"https://api.openai.com/compliance/cookie_requirements", "https://chatgpt.com/"}, refusals: []string{"unsupported_country"}},
	{Id: "claude", Name: "Claude", Category: CategoryAI, targets: []string{"https://claude.ai/login"}, refusals: []string{"unavailable-in-region"}},
	{Id: "gemini", Name: "Gemini", Category: CategoryAI, targets: []string{"https://gemini.google.com/"}},
	{Id: "copilot", Name: "Copilot", Category: CategoryAI, targets: []string{"https://copilot.microsoft.com/"}},
	{Id: "grok", Name: "Grok", Category: CategoryAI, targets: []string{"https://grok.com/"}},
	{Id: "perplexity", Name: "Perplexity", Category: CategoryAI, targets: []string{"https://www.perplexity.ai/"}},
	{Id: "deepseek", Name: "DeepSeek", Category: CategoryAI, targets: []string{"https://chat.deepseek.com/"}},
	{Id: "midjourney", Name: "Midjourney", Category: CategoryAI, targets: []string{"https://www.midjourney.com/"}},

	{Id: "youtube", Name: "YouTube", Category: CategoryMedia, targets: []string{"https://www.youtube.com/", "https://i.ytimg.com/generate_204", "https://redirector.googlevideo.com/generate_204"}},
	{Id: "spotify", Name: "Spotify", Category: CategoryMedia, targets: []string{"https://open.spotify.com/", "https://apresolve.spotify.com/", "https://accounts.spotify.com/"}},
	{Id: "netflix", Name: "Netflix", Category: CategoryMedia, targets: []string{"https://www.netflix.com/"}},
	{Id: "soundcloud", Name: "SoundCloud", Category: CategoryMedia, targets: []string{"https://soundcloud.com/"}},
	{Id: "applemusic", Name: "Apple Music", Category: CategoryMedia, targets: []string{"https://music.apple.com/"}},
	{Id: "twitch", Name: "Twitch", Category: CategoryMedia, targets: []string{"https://www.twitch.tv/"}},
	{Id: "kick", Name: "Kick", Category: CategoryMedia, targets: []string{"https://kick.com/"}, anyAnswer: true},
	{Id: "disney", Name: "Disney+", Category: CategoryMedia, targets: []string{"https://www.disneyplus.com/"}, refusals: []string{"/unavailable"}},
	{Id: "primevideo", Name: "Prime Video", Category: CategoryMedia, targets: []string{"https://www.primevideo.com/"}},

	{Id: "instagram", Name: "Instagram", Category: CategorySocial, targets: []string{"https://www.instagram.com/", "https://i.instagram.com/"}},
	{Id: "telegram", Name: "Telegram", Category: CategorySocial, targets: []string{"149.154.167.51:443", "https://telegram.org/", "https://web.telegram.org/"}},
	{Id: "whatsapp", Name: "WhatsApp", Category: CategorySocial, targets: []string{"https://web.whatsapp.com/", "g.whatsapp.net:443"}},
	{Id: "tiktok", Name: "TikTok", Category: CategorySocial, targets: []string{"https://www.tiktok.com/"}},
	{Id: "x", Name: "X", Category: CategorySocial, targets: []string{"https://x.com/", "https://api.x.com/"}, anyAnswer: true},
	{Id: "facebook", Name: "Facebook", Category: CategorySocial, targets: []string{"https://www.facebook.com/"}},
	{Id: "threads", Name: "Threads", Category: CategorySocial, targets: []string{"https://www.threads.com/"}},
	{Id: "discord", Name: "Discord", Category: CategorySocial, targets: []string{"https://discord.com/api/v10/gateway", "https://gateway.discord.gg/"}},
	{Id: "reddit", Name: "Reddit", Category: CategorySocial, targets: []string{"https://www.reddit.com/"}, anyAnswer: true},
	{Id: "snapchat", Name: "Snapchat", Category: CategorySocial, targets: []string{"https://www.snapchat.com/"}},
	{Id: "pinterest", Name: "Pinterest", Category: CategorySocial, targets: []string{"https://www.pinterest.com/"}},
	{Id: "linkedin", Name: "LinkedIn", Category: CategorySocial, targets: []string{"https://www.linkedin.com/"}},

	{Id: "codm", Name: "Call of Duty Mobile", Category: CategoryGames, targets: []string{"https://west-midas.codm.activision.com/", "https://west-mrms.codm.activision.com/", "https://www.callofduty.com/"}, anyAnswer: true},
	{Id: "steam", Name: "Steam", Category: CategoryGames, targets: []string{"https://store.steampowered.com/", "https://api.steampowered.com/ISteamWebAPIUtil/GetServerInfo/v1/", "https://steamcommunity.com/"}},
	{Id: "playstation", Name: "PlayStation", Category: CategoryGames, targets: []string{"https://store.playstation.com/", "https://ca.account.sony.com/", "https://auth.api.sonyentertainmentnetwork.com/"}, anyAnswer: true},
	{Id: "xbox", Name: "Xbox", Category: CategoryGames, targets: []string{"https://www.xbox.com/", "https://title.mgt.xboxlive.com/"}, anyAnswer: true},
	{Id: "nintendo", Name: "Nintendo", Category: CategoryGames, targets: []string{"https://www.nintendo.com/", "https://accounts.nintendo.com/"}, anyAnswer: true},
	{Id: "epic", Name: "Epic Games", Category: CategoryGames, targets: []string{"https://store.epicgames.com/", "https://account-public-service-prod03.ol.epicgames.com/"}, anyAnswer: true},
	{Id: "pubgm", Name: "PUBG Mobile", Category: CategoryGames, targets: []string{"https://www.pubgmobile.com/"}, anyAnswer: true},
	{Id: "supercell", Name: "Supercell", Category: CategoryGames, targets: []string{"https://supercell.com/", "game.clashofclans.com:9339"}, anyAnswer: true},
	{Id: "roblox", Name: "Roblox", Category: CategoryGames, targets: []string{"https://www.roblox.com/"}},
	{Id: "ea", Name: "EA", Category: CategoryGames, targets: []string{"https://www.ea.com/", "https://accounts.ea.com/"}, anyAnswer: true},
	{Id: "riot", Name: "Riot Games", Category: CategoryGames, targets: []string{"https://auth.riotgames.com/", "https://www.riotgames.com/"}, anyAnswer: true},
	{Id: "battlenet", Name: "Battle.net", Category: CategoryGames, targets: []string{"https://account.battle.net/", "https://us.battle.net/"}, anyAnswer: true},
	{Id: "minecraft", Name: "Minecraft", Category: CategoryGames, targets: []string{"https://www.minecraft.net/", "https://sessionserver.mojang.com/"}, anyAnswer: true},

	{Id: "google", Name: "Google", Category: CategoryTools, targets: []string{"https://www.google.com/generate_204"}},
	{Id: "googleplay", Name: "Google Play", Category: CategoryTools, targets: []string{"https://play.google.com/", "https://play.googleapis.com/generate_204"}},
	{Id: "appstore", Name: "App Store", Category: CategoryTools, targets: []string{"https://apps.apple.com/"}},
	{Id: "github", Name: "GitHub", Category: CategoryTools, targets: []string{"https://github.com/", "https://api.github.com/", "https://raw.githubusercontent.com/"}},
	{Id: "docker", Name: "Docker Hub", Category: CategoryTools, targets: []string{"https://auth.docker.io/token", "https://hub.docker.com/"}},
	{Id: "cloudflare", Name: "Cloudflare", Category: CategoryTools, targets: []string{"https://www.cloudflare.com/cdn-cgi/trace"}},
	{Id: "figma", Name: "Figma", Category: CategoryTools, targets: []string{"https://www.figma.com/"}},
	{Id: "canva", Name: "Canva", Category: CategoryTools, targets: []string{"https://www.canva.com/"}, anyAnswer: true},
	{Id: "notion", Name: "Notion", Category: CategoryTools, targets: []string{"https://www.notion.com/"}},
	{Id: "paypal", Name: "PayPal", Category: CategoryTools, targets: []string{"https://www.paypal.com/"}},
	{Id: "zoom", Name: "Zoom", Category: CategoryTools, targets: []string{"https://zoom.us/"}},
	{Id: "wikipedia", Name: "Wikipedia", Category: CategoryTools, targets: []string{"https://www.wikipedia.org/"}},
}

var siteByID = map[string]Site{}

func init() {
	for _, s := range Catalog {
		siteByID[s.Id] = s
	}
}
