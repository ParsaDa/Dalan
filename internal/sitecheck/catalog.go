// Package sitecheck says whether well-known services open from a server or through one of its tunnels, and which
// service a destination belongs to.
package sitecheck

import (
	"net/netip"
	"strings"
)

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
	// domains are the service's own names; subdomains count too.
	domains []string
	// networks are the addresses its app connects to without a name.
	networks []netip.Prefix
}

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, p := range list {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

// Catalog is the list the panel tests, in the order it is shown.
var Catalog = []Site{
	{Id: "chatgpt", Name: "ChatGPT", Category: CategoryAI, targets: []string{"https://api.openai.com/compliance/cookie_requirements", "https://chatgpt.com/"}, refusals: []string{"unsupported_country"}, domains: []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com"}},
	{Id: "claude", Name: "Claude", Category: CategoryAI, targets: []string{"https://claude.ai/login"}, refusals: []string{"unavailable-in-region"}, domains: []string{"claude.ai", "claude.com", "anthropic.com", "claudeusercontent.com"}},
	{Id: "gemini", Name: "Gemini", Category: CategoryAI, targets: []string{"https://gemini.google.com/"}, domains: []string{"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com"}},
	{Id: "copilot", Name: "Copilot", Category: CategoryAI, targets: []string{"https://copilot.microsoft.com/"}, domains: []string{"copilot.microsoft.com", "githubcopilot.com"}},
	{Id: "grok", Name: "Grok", Category: CategoryAI, targets: []string{"https://grok.com/"}, domains: []string{"grok.com", "x.ai"}},
	{Id: "perplexity", Name: "Perplexity", Category: CategoryAI, targets: []string{"https://www.perplexity.ai/"}, domains: []string{"perplexity.ai"}},
	{Id: "deepseek", Name: "DeepSeek", Category: CategoryAI, targets: []string{"https://chat.deepseek.com/"}, domains: []string{"deepseek.com"}},
	{Id: "midjourney", Name: "Midjourney", Category: CategoryAI, targets: []string{"https://www.midjourney.com/"}, domains: []string{"midjourney.com"}},

	{Id: "youtube", Name: "YouTube", Category: CategoryMedia, targets: []string{"https://www.youtube.com/", "https://i.ytimg.com/generate_204", "https://redirector.googlevideo.com/generate_204"}, domains: []string{"youtube.com", "youtu.be", "ytimg.com", "googlevideo.com", "youtubei.googleapis.com", "youtube-nocookie.com"}},
	{Id: "spotify", Name: "Spotify", Category: CategoryMedia, targets: []string{"https://open.spotify.com/", "https://apresolve.spotify.com/", "https://accounts.spotify.com/"}, domains: []string{"spotify.com", "scdn.co", "spotifycdn.com", "spotifycdn.net"}},
	{Id: "netflix", Name: "Netflix", Category: CategoryMedia, targets: []string{"https://www.netflix.com/"}, domains: []string{"netflix.com", "nflxvideo.net", "nflximg.net", "nflxso.net", "nflxext.com"}},
	{Id: "soundcloud", Name: "SoundCloud", Category: CategoryMedia, targets: []string{"https://soundcloud.com/"}, domains: []string{"soundcloud.com", "sndcdn.com"}},
	{Id: "applemusic", Name: "Apple Music", Category: CategoryMedia, targets: []string{"https://music.apple.com/"}, domains: []string{"music.apple.com", "itunes.apple.com"}},
	{Id: "twitch", Name: "Twitch", Category: CategoryMedia, targets: []string{"https://www.twitch.tv/"}, domains: []string{"twitch.tv", "ttvnw.net", "jtvnw.net"}},
	{Id: "kick", Name: "Kick", Category: CategoryMedia, targets: []string{"https://kick.com/"}, anyAnswer: true, domains: []string{"kick.com", "live-video.net"}},
	{Id: "disney", Name: "Disney+", Category: CategoryMedia, targets: []string{"https://www.disneyplus.com/"}, refusals: []string{"/unavailable"}, domains: []string{"disneyplus.com", "disney-plus.net", "dssott.com", "bamgrid.com"}},
	{Id: "primevideo", Name: "Prime Video", Category: CategoryMedia, targets: []string{"https://www.primevideo.com/"}, domains: []string{"primevideo.com", "aiv-cdn.net", "aiv-delivery.net"}},

	{Id: "instagram", Name: "Instagram", Category: CategorySocial, targets: []string{"https://www.instagram.com/", "https://i.instagram.com/"}, domains: []string{"instagram.com", "cdninstagram.com"}},
	{Id: "telegram", Name: "Telegram", Category: CategorySocial, targets: []string{"149.154.167.51:443", "https://telegram.org/", "https://web.telegram.org/"}, domains: []string{"telegram.org", "t.me", "telegram.me", "telegra.ph", "cdn-telegram.org"}, networks: prefixes("149.154.160.0/20", "91.108.4.0/22", "91.108.8.0/21", "91.108.16.0/21", "91.108.56.0/22", "91.105.192.0/23", "95.161.64.0/20", "185.76.151.0/24", "2001:67c:4e8::/48", "2001:b28:f23c::/47", "2001:b28:f23f::/48", "2a0a:f280::/32")},
	{Id: "whatsapp", Name: "WhatsApp", Category: CategorySocial, targets: []string{"https://web.whatsapp.com/", "g.whatsapp.net:443"}, domains: []string{"whatsapp.com", "whatsapp.net", "wa.me"}},
	{Id: "tiktok", Name: "TikTok", Category: CategorySocial, targets: []string{"https://www.tiktok.com/"}, domains: []string{"tiktok.com", "tiktokv.com", "tiktokcdn.com", "tiktokcdn-us.com", "tiktokw.us", "musical.ly", "ibyteimg.com", "byteoversea.com"}},
	{Id: "x", Name: "X", Category: CategorySocial, targets: []string{"https://x.com/", "https://api.x.com/"}, anyAnswer: true, domains: []string{"x.com", "twitter.com", "twimg.com", "t.co"}},
	{Id: "facebook", Name: "Facebook", Category: CategorySocial, targets: []string{"https://www.facebook.com/"}, domains: []string{"facebook.com", "fbcdn.net", "fb.com", "messenger.com", "facebook.net"}},
	{Id: "threads", Name: "Threads", Category: CategorySocial, targets: []string{"https://www.threads.com/"}, domains: []string{"threads.com", "threads.net"}},
	{Id: "discord", Name: "Discord", Category: CategorySocial, targets: []string{"https://discord.com/api/v10/gateway", "https://gateway.discord.gg/"}, domains: []string{"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media"}},
	{Id: "reddit", Name: "Reddit", Category: CategorySocial, targets: []string{"https://www.reddit.com/"}, anyAnswer: true, domains: []string{"reddit.com", "redd.it", "redditstatic.com", "redditmedia.com"}},
	{Id: "snapchat", Name: "Snapchat", Category: CategorySocial, targets: []string{"https://www.snapchat.com/"}, domains: []string{"snapchat.com", "sc-cdn.net", "snapkit.com", "sc-gw.com"}},
	{Id: "pinterest", Name: "Pinterest", Category: CategorySocial, targets: []string{"https://www.pinterest.com/"}, domains: []string{"pinterest.com", "pinimg.com"}},
	{Id: "linkedin", Name: "LinkedIn", Category: CategorySocial, targets: []string{"https://www.linkedin.com/"}, domains: []string{"linkedin.com", "licdn.com"}},

	{Id: "codm", Name: "Call of Duty Mobile", Category: CategoryGames, targets: []string{"https://west-midas.codm.activision.com/", "https://west-mrms.codm.activision.com/", "https://www.callofduty.com/"}, anyAnswer: true, domains: []string{"codm.activision.com", "callofduty.com", "codm.garena.com"}},
	{Id: "steam", Name: "Steam", Category: CategoryGames, targets: []string{"https://store.steampowered.com/", "https://api.steampowered.com/ISteamWebAPIUtil/GetServerInfo/v1/", "https://steamcommunity.com/"}, domains: []string{"steampowered.com", "steamcommunity.com", "steamstatic.com", "steamcontent.com", "steamusercontent.com", "steamserver.net"}},
	{Id: "playstation", Name: "PlayStation", Category: CategoryGames, targets: []string{"https://store.playstation.com/", "https://ca.account.sony.com/", "https://auth.api.sonyentertainmentnetwork.com/"}, anyAnswer: true, domains: []string{"playstation.com", "playstation.net", "sonyentertainmentnetwork.com", "account.sony.com"}},
	{Id: "xbox", Name: "Xbox", Category: CategoryGames, targets: []string{"https://www.xbox.com/", "https://title.mgt.xboxlive.com/"}, anyAnswer: true, domains: []string{"xbox.com", "xboxlive.com", "xboxservices.com"}},
	{Id: "nintendo", Name: "Nintendo", Category: CategoryGames, targets: []string{"https://www.nintendo.com/", "https://accounts.nintendo.com/"}, anyAnswer: true, domains: []string{"nintendo.com", "nintendo.net"}},
	{Id: "epic", Name: "Epic Games", Category: CategoryGames, targets: []string{"https://store.epicgames.com/", "https://account-public-service-prod03.ol.epicgames.com/"}, anyAnswer: true, domains: []string{"epicgames.com", "epicgames.dev", "fortnite.com", "unrealengine.com"}},
	{Id: "pubgm", Name: "PUBG Mobile", Category: CategoryGames, targets: []string{"https://www.pubgmobile.com/"}, anyAnswer: true, domains: []string{"pubgmobile.com", "igamecj.com", "proximabeta.com", "pubgmobile.live"}},
	{Id: "supercell", Name: "Supercell", Category: CategoryGames, targets: []string{"https://supercell.com/", "game.clashofclans.com:9339"}, anyAnswer: true, domains: []string{"supercell.com", "clashofclans.com", "clashroyaleapp.com", "brawlstarsgame.com", "brawlstars.com"}},
	{Id: "roblox", Name: "Roblox", Category: CategoryGames, targets: []string{"https://www.roblox.com/"}, domains: []string{"roblox.com", "rbxcdn.com"}},
	{Id: "ea", Name: "EA", Category: CategoryGames, targets: []string{"https://www.ea.com/", "https://accounts.ea.com/"}, anyAnswer: true, domains: []string{"ea.com", "origin.com", "easports.com"}},
	{Id: "riot", Name: "Riot Games", Category: CategoryGames, targets: []string{"https://auth.riotgames.com/", "https://www.riotgames.com/"}, anyAnswer: true, domains: []string{"riotgames.com", "leagueoflegends.com", "playvalorant.com", "riotcdn.net", "pvp.net"}},
	{Id: "battlenet", Name: "Battle.net", Category: CategoryGames, targets: []string{"https://account.battle.net/", "https://us.battle.net/"}, anyAnswer: true, domains: []string{"battle.net", "blizzard.com", "demonware.net", "activision.com"}},
	{Id: "minecraft", Name: "Minecraft", Category: CategoryGames, targets: []string{"https://www.minecraft.net/", "https://sessionserver.mojang.com/"}, anyAnswer: true, domains: []string{"minecraft.net", "mojang.com", "minecraftservices.com"}},

	{Id: "google", Name: "Google", Category: CategoryTools, targets: []string{"https://www.google.com/generate_204"}, domains: []string{"google.com", "gstatic.com", "googleapis.com", "googleusercontent.com"}},
	{Id: "googleplay", Name: "Google Play", Category: CategoryTools, targets: []string{"https://play.google.com/", "https://play.googleapis.com/generate_204"}, domains: []string{"play.google.com", "play.googleapis.com", "gvt1.com"}},
	{Id: "appstore", Name: "App Store", Category: CategoryTools, targets: []string{"https://apps.apple.com/"}, domains: []string{"apps.apple.com", "mzstatic.com", "appstore.com"}},
	{Id: "github", Name: "GitHub", Category: CategoryTools, targets: []string{"https://github.com/", "https://api.github.com/", "https://raw.githubusercontent.com/"}, domains: []string{"github.com", "githubusercontent.com", "githubassets.com", "ghcr.io"}},
	{Id: "docker", Name: "Docker Hub", Category: CategoryTools, targets: []string{"https://auth.docker.io/token", "https://hub.docker.com/"}, domains: []string{"docker.com", "docker.io"}},
	{Id: "cloudflare", Name: "Cloudflare", Category: CategoryTools, targets: []string{"https://www.cloudflare.com/cdn-cgi/trace"}, domains: []string{"cloudflare.com", "cloudflareclient.com"}},
	{Id: "figma", Name: "Figma", Category: CategoryTools, targets: []string{"https://www.figma.com/"}, domains: []string{"figma.com"}},
	{Id: "canva", Name: "Canva", Category: CategoryTools, targets: []string{"https://www.canva.com/"}, anyAnswer: true, domains: []string{"canva.com"}},
	{Id: "notion", Name: "Notion", Category: CategoryTools, targets: []string{"https://www.notion.com/"}, domains: []string{"notion.com", "notion.so", "notion.site"}},
	{Id: "paypal", Name: "PayPal", Category: CategoryTools, targets: []string{"https://www.paypal.com/"}, domains: []string{"paypal.com", "paypalobjects.com"}},
	{Id: "zoom", Name: "Zoom", Category: CategoryTools, targets: []string{"https://zoom.us/"}, domains: []string{"zoom.us", "zoom.com"}},
	{Id: "wikipedia", Name: "Wikipedia", Category: CategoryTools, targets: []string{"https://www.wikipedia.org/"}, domains: []string{"wikipedia.org", "wikimedia.org"}},
}

var (
	byDomain  = map[string]string{}
	byNetwork []networkOwner
	siteByID  = map[string]Site{}
)

type networkOwner struct {
	prefix netip.Prefix
	id     string
}

func init() {
	for _, s := range Catalog {
		siteByID[s.Id] = s
		for _, d := range s.domains {
			byDomain[d] = s.Id
		}
		for _, p := range s.networks {
			byNetwork = append(byNetwork, networkOwner{p, s.Id})
		}
	}
}

// ServiceOf names the service a host name or address belongs to, or "" for none; the longest name wins, so
// play.google.com is Google Play and not Google.
func ServiceOf(host string) string {
	if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		for _, n := range byNetwork {
			if n.prefix.Contains(addr.Unmap()) {
				return n.id
			}
		}
		return ""
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for host != "" {
		if id, ok := byDomain[host]; ok {
			return id
		}
		_, rest, ok := strings.Cut(host, ".")
		if !ok {
			return ""
		}
		host = rest
	}
	return ""
}
