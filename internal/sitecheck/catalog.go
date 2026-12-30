// Package sitecheck says whether well-known services open from a server or through one of its tunnels.
package sitecheck

import "net/netip"

const (
	CategoryAI     = "ai"
	CategoryMedia  = "media"
	CategorySocial = "social"
	CategoryGames  = "games"
	// CategoryMatches holds the servers matches run on; they answer nothing but a ping.
	CategoryMatches = "matches"
	CategoryTools   = "tools"
	CategoryCustom  = "custom"
)

// Site is one service of the list.
type Site struct {
	Id       string `json:"id" example:"chatgpt"`
	Name     string `json:"name" example:"ChatGPT"`
	Category string `json:"category" example:"ai"`
	// PingOnly marks a server that is only pinged, so it says nothing about what opens.
	PingOnly bool `json:"pingOnly" example:"false"`

	// targets are asked in order: "https://…" or "host:port". The first is the service itself, the rest are
	// hosts its app needs.
	targets []string
	// refusals are texts in the answer or its redirect that mean the country is not served.
	refusals []string
	// anyAnswer marks a service that turns programs away with 403 wherever they ask from.
	anyAnswer bool
	// anyProtocol marks an address that need not be a web page, such as a game server on a port of its own.
	anyProtocol bool
	// pings are addresses in one place, the surest first: the first that answers stands for all of them.
	pings []netip.Addr
}

// Pings are the addresses of a PingOnly site.
func (s Site) Pings() []netip.Addr { return s.pings }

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

	// From captures of real play: first what matches ran on, then the points the game probes before a match.
	{Id: "codm-de", Name: "CODM Germany", Category: CategoryMatches, PingOnly: true, pings: addrs("162.62.62.152", "43.131.34.142", "43.157.66.74", "43.131.14.191", "162.62.228.37", "43.157.111.37", "43.131.46.208", "43.157.103.84", "43.131.16.34", "43.157.50.63", "43.157.91.199", "162.62.232.179", "43.157.124.105", "43.157.72.237", "49.51.164.48", "43.131.58.61")},
	{Id: "codm-gb", Name: "CODM United Kingdom", Category: CategoryMatches, PingOnly: true, pings: addrs("193.118.33.18", "193.118.33.38", "193.118.33.58", "193.118.33.22", "98.98.143.150", "98.98.143.158", "193.118.33.46", "193.118.33.42")},
	{Id: "codm-ae", Name: "CODM UAE", Category: CategoryMatches, PingOnly: true, pings: addrs("128.14.7.214", "128.14.7.132", "128.14.7.249", "128.14.7.233", "128.14.7.146", "128.14.7.248")},
	{Id: "codm-in", Name: "CODM India", Category: CategoryMatches, PingOnly: true, pings: addrs("156.59.186.22", "156.59.186.17", "156.59.186.9", "156.59.186.28", "156.59.186.18", "156.59.186.13", "156.59.186.19")},
	{Id: "codm-sg", Name: "CODM Singapore", Category: CategoryMatches, PingOnly: true, pings: addrs("43.166.216.37", "43.172.21.168", "43.172.8.144", "43.172.37.107", "43.172.37.93")},
	{Id: "codm-jp", Name: "CODM Japan", Category: CategoryMatches, PingOnly: true, pings: addrs("43.167.243.67", "43.163.201.139", "43.133.198.250", "43.167.171.6", "150.109.203.155")},
	{Id: "codm-au", Name: "CODM Australia", Category: CategoryMatches, PingOnly: true, pings: addrs("162.128.116.170", "162.128.116.165", "162.128.116.163", "162.128.116.172", "162.128.116.167")},
	{Id: "codm-ke", Name: "CODM Kenya", Category: CategoryMatches, PingOnly: true, pings: addrs("128.1.173.244", "128.1.173.247", "128.1.173.246", "128.1.173.245")},
	{Id: "codm-ng", Name: "CODM Nigeria", Category: CategoryMatches, PingOnly: true, pings: addrs("104.166.147.181", "104.166.147.180", "23.248.172.62", "104.166.147.179", "104.166.145.126", "104.166.147.194", "104.166.145.122")},
	{Id: "codm-za", Name: "CODM South Africa", Category: CategoryMatches, PingOnly: true, pings: addrs("128.1.230.251", "98.98.203.242", "107.155.35.8", "107.155.35.5", "107.155.35.3", "107.155.35.9")},
	{Id: "codm-br", Name: "CODM Brazil", Category: CategoryMatches, PingOnly: true, pings: addrs("43.157.139.95", "43.166.81.149", "43.157.190.12", "43.157.171.149", "43.157.190.36", "43.157.153.198", "43.157.162.202", "43.157.187.232", "43.166.76.223", "43.166.80.71")},
	{Id: "codm-cl", Name: "CODM Chile", Category: CategoryMatches, PingOnly: true, pings: addrs("98.98.9.180", "98.98.9.163", "98.98.9.171", "98.98.9.179", "98.98.9.172", "98.98.9.173", "98.98.9.164")},
	{Id: "codm-mx", Name: "CODM Mexico", Category: CategoryMatches, PingOnly: true, pings: addrs("98.98.21.78", "98.98.21.87", "98.98.21.70", "98.98.21.100", "98.98.21.72", "98.98.21.93", "98.98.21.68", "98.98.21.66", "98.98.21.88", "98.98.21.82")},
	{Id: "codm-ca", Name: "CODM Canada", Category: CategoryMatches, PingOnly: true, pings: addrs("128.1.253.201", "128.1.253.194", "128.1.253.196", "128.1.253.198", "128.1.253.200")},
	{Id: "codm-us", Name: "CODM United States", Category: CategoryMatches, PingOnly: true, pings: addrs("43.166.239.151", "98.98.97.54", "98.98.97.46", "98.98.97.26", "128.14.17.34", "23.248.189.230", "98.98.97.42", "43.153.63.230", "98.96.204.214", "43.166.130.234", "98.96.204.210", "98.98.97.30")},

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
