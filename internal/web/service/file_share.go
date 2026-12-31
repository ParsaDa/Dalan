package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
)

const (
	// SharePath is where the subscription server answers download links.
	SharePath = "/f/"

	shareMaxHours   = 24 * 365
	shareTries      = 5
	shareLockFor    = 10 * time.Minute
	shareTicketFor  = 24 * time.Hour
	shareTokenBytes = 18
)

var (
	// ErrShareGone covers a wrong, stopped, ended and used-up link alike, so nobody learns which it was.
	ErrShareGone    = errors.New("no such link")
	ErrShareWrong   = errors.New("wrong password")
	ErrShareTooMany = errors.New("too many tries")
)

// FileShareRequest is what the owner chose for a new link.
type FileShareRequest struct {
	Server string `json:"server" example:"direct"`
	Path   string `json:"path" example:"/srv/files/client-guide.pdf"`
	// Hours the link works, 0 for no end.
	Hours int `json:"hours" example:"24"`
	// MaxDownloads is 0 for no limit.
	MaxDownloads int  `json:"maxDownloads" example:"5"`
	Password     bool `json:"password" example:"true"`
	// Straight has the node serve its file itself instead of through this server.
	Straight bool `json:"straight" example:"false"`
}

// FileShareView is a link as the panel shows it.
type FileShareView struct {
	model.FileShare
	Server      string `json:"server" example:"direct"`
	URL         string `json:"url" example:"https://sub.example.com:2096/f/q7Xv2mKd9RtLw4Zs8NcBx1aQ"`
	HasPassword bool   `json:"hasPassword" example:"true"`
	// Password is only told once, when the link is made.
	Password string `json:"password" example:"cedar-86-cloud"`
	// Over tells that the link ended or used up its downloads.
	Over bool `json:"over" example:"false"`
}

type FileShareService struct {
	settings SettingService
	tunnels  TunnelService
}

func shareNow() int64 { return time.Now().Unix() }

func (s *FileShareService) view(row model.FileShare, host string) FileShareView {
	v := FileShareView{FileShare: row, Server: serverKey(row.NodeId), HasPassword: row.PasswordHash != "", Over: over(row)}
	v.URL = row.RemoteURL
	if !row.Straight {
		v.URL = s.base(host) + SharePath + row.Token
	}
	return v
}

func over(row model.FileShare) bool {
	return (row.ExpiresAt != 0 && row.ExpiresAt <= shareNow()) || (row.MaxDownloads != 0 && row.Downloads >= row.MaxDownloads)
}

// base is the address of the subscription server, never the panel's.
func (s *FileShareService) base(host string) string {
	if uri, err := s.settings.GetSubURI(); err == nil && uri != "" {
		if u, err := url.Parse(uri); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	return s.settings.BuildSubURIBase(host)
}

// Create makes a link. host is the name the panel is visited under, used when no domain is set.
func (s *FileShareService) Create(ctx context.Context, on FileHost, nodeID int, host string, req FileShareRequest) (FileShareView, error) {
	if req.Hours < 0 || req.Hours > shareMaxHours || req.MaxDownloads < 0 || req.MaxDownloads > 1000 {
		return FileShareView{}, errors.New("this limit is out of range")
	}
	entry, err := on.Stat(ctx, req.Path, true)
	if err != nil {
		return FileShareView{}, err
	}
	row := model.FileShare{NodeId: nodeID, Path: entry.Path, Name: entry.Name, Dir: entry.Dir, Size: entry.Size, CreatedAt: shareNow(), MaxDownloads: req.MaxDownloads}
	if req.Hours > 0 {
		row.ExpiresAt = row.CreatedAt + int64(req.Hours)*3600
	}
	password := ""
	if req.Straight && nodeID != 0 {
		node, err := s.tunnels.remoteFor(nodeID)
		if err != nil {
			return FileShareView{}, err
		}
		req.Server, req.Straight = "", false
		var made FileShareView
		if err := node.FilesCall(ctx, "share", nil, req, &made); err != nil {
			return FileShareView{}, err
		}
		row.Straight, row.RemoteId, row.RemoteURL, password = true, made.Id, made.URL, made.Password
	} else {
		if on, err := s.settings.GetSubEnable(); err != nil || !on {
			return FileShareView{}, errors.New("links are served by the subscription server, which is off; turn it on in Settings, Subscription")
		}
		if req.Password {
			password = newSharePassword()
		}
	}
	if row.Token, err = randomToken(shareTokenBytes); err != nil {
		return FileShareView{}, err
	}
	if row.Key, err = randomToken(shareTokenBytes); err != nil {
		return FileShareView{}, err
	}
	if password != "" {
		if row.PasswordHash, err = crypto.HashPasswordAsBcrypt(password); err != nil {
			return FileShareView{}, err
		}
	}
	if err := database.GetDB().Create(&row).Error; err != nil {
		return FileShareView{}, err
	}
	v := s.view(row, host)
	v.Password = password
	return v, nil
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

var shareWords = strings.Fields(`amber anchor apple arrow aspen autumn bamboo basil beach berry birch blossom bridge bronze brook cactus
candle canyon castle cedar cherry cliff cloud clover cobalt comet copper coral cotton crane crystal daisy dawn delta desert dove dune eagle
echo ember falcon feather fern field fig flame flint forest fox garden ginger glacier grape grove harbor hazel heron hill honey horizon
indigo iris island ivory ivy jade jasmine juniper kettle lagoon lake lantern lark laurel lemon lilac lily linen lotus maple marble meadow
melon mint mist moon moss mountain nectar north oak oasis ocean olive onyx opal orange orbit orchid otter owl palm paper peach pearl pebble
pepper pine planet plum pond poppy prairie quartz quill rain raven reef ridge river robin rose ruby saffron sage sail sand shadow shell silk
silver sky slate snow sparrow spring spruce star stone storm stream summer sun swan thistle thunder tide tiger timber topaz tulip valley
velvet violet walnut water wave willow wind winter wolf wren zephyr`)

// newSharePassword is easy to read out over the phone; five tries every ten minutes make it hard to guess.
func newSharePassword() string {
	pick := func(n int) int {
		i, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
		if err != nil {
			panic(err)
		}
		return int(i.Int64())
	}
	return shareWords[pick(len(shareWords))] + "-" + strconv.Itoa(10+pick(90)) + "-" + shareWords[pick(len(shareWords))]
}

// List returns the links made here, newest first. Nodes are asked how often their own links were used.
func (s *FileShareService) List(ctx context.Context, host string) ([]FileShareView, error) {
	var rows []model.FileShare
	if err := database.GetDB().Order("id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	asked := map[int]map[int]FileShareView{}
	var mu sync.Mutex
	var wait sync.WaitGroup
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids := map[int]bool{}
	for _, row := range rows {
		if row.Straight {
			ids[row.NodeId] = true
		}
	}
	for id := range ids {
		wait.Go(func() {
			node, err := s.tunnels.remoteFor(id)
			if err != nil {
				return
			}
			var theirs []FileShareView
			if node.FilesCall(ctx, "shares", nil, nil, &theirs) != nil {
				return
			}
			byID := map[int]FileShareView{}
			for _, v := range theirs {
				byID[v.Id] = v
			}
			mu.Lock()
			asked[id] = byID
			mu.Unlock()
		})
	}
	wait.Wait()
	out := []FileShareView{}
	for _, row := range rows {
		if theirs := asked[row.NodeId]; row.Straight && theirs != nil {
			now, there := theirs[row.RemoteId]
			if !there {
				// Stopped on the node, or its file was deleted there.
				if err := database.GetDB().Delete(&row).Error; err != nil {
					return nil, err
				}
				continue
			}
			row.Downloads = now.Downloads
		}
		out = append(out, s.view(row, host))
	}
	return out, nil
}

// Stop ends a link at once, on the node too when the node serves it.
func (s *FileShareService) Stop(ctx context.Context, id int) (model.FileShare, error) {
	var row model.FileShare
	if err := database.GetDB().First(&row, id).Error; err != nil {
		if database.IsNotFound(err) {
			return row, errors.New("this link is already stopped")
		}
		return row, err
	}
	if row.Straight {
		node, err := s.tunnels.remoteFor(row.NodeId)
		if err == nil {
			err = node.FilesCall(ctx, "share/stop", nil, map[string]any{"id": row.RemoteId}, nil)
		}
		if err != nil && !strings.Contains(err.Error(), "already stopped") {
			return row, fmt.Errorf("the link still works, because its server could not be told: %w", err)
		}
	}
	return row, database.GetDB().Delete(&row).Error
}

// follow keeps links on files that were renamed or moved, and stops those whose file is gone.
func (s *FileShareService) follow(nodeID int, moved []files.FileMove) {
	if len(moved) == 0 {
		return
	}
	var rows []model.FileShare
	db := database.GetDB()
	if db.Where("node_id = ?", nodeID).Find(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		for _, m := range moved {
			rest, under := strings.CutPrefix(row.Path+"/", strings.TrimSuffix(m.From, "/")+"/")
			if !under {
				continue
			}
			if m.To == "" {
				db.Delete(&row)
				break
			}
			row.Path = path.Join(m.To, rest)
			row.Name = path.Base(row.Path)
			db.Model(&row).Updates(map[string]any{"path": row.Path, "name": row.Name})
			break
		}
	}
}

func (s *FileShareService) forgetEnded(before time.Time) error {
	return database.GetDB().Where("expires_at <> 0 AND expires_at < ?", before.Unix()).Delete(&model.FileShare{}).Error
}

// Visit is a live link as its guest sees it.
type Visit struct {
	row model.FileShare
}

func (v Visit) Name() string {
	if v.row.Dir {
		return v.row.Name + ".zip"
	}
	return v.row.Name
}

func (v Visit) Size() int64         { return v.row.Size }
func (v Visit) Dir() bool           { return v.row.Dir }
func (v Visit) ExpiresAt() int64    { return v.row.ExpiresAt }
func (v Visit) NeedsPassword() bool { return v.row.PasswordHash != "" }

// Open finds the live link behind a token.
func (s *FileShareService) Open(token string) (Visit, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(shareTokenBytes) {
		return Visit{}, ErrShareGone
	}
	var row model.FileShare
	if err := database.GetDB().Where("token = ?", token).Limit(1).Find(&row).Error; err != nil || row.Id == 0 || row.Straight || over(row) {
		return Visit{}, ErrShareGone
	}
	return Visit{row}, nil
}

type shareGuesses struct {
	mu    sync.Mutex
	links map[int]*guessed
}

type guessed struct {
	wrong int
	until time.Time
}

var guesses = shareGuesses{links: map[int]*guessed{}}

// CheckPassword counts wrong tries per link: counting per visitor would let many addresses guess together.
func (v Visit) CheckPassword(password string) error {
	guesses.mu.Lock()
	defer guesses.mu.Unlock()
	g := guesses.links[v.row.Id]
	if g == nil {
		g = &guessed{}
		guesses.links[v.row.Id] = g
	}
	if g.wrong >= shareTries {
		if time.Now().Before(g.until) {
			return ErrShareTooMany
		}
		g.wrong = 0
	}
	if crypto.CheckPasswordHash(v.row.PasswordHash, strings.ToLower(strings.TrimSpace(password))) {
		delete(guesses.links, v.row.Id)
		return nil
	}
	g.wrong++
	if g.wrong >= shareTries {
		g.until = time.Now().Add(shareLockFor)
		return ErrShareTooMany
	}
	return ErrShareWrong
}

func (v Visit) sign(nonce string, until int64) string {
	mac := hmac.New(sha256.New, []byte(v.row.Key))
	fmt.Fprintf(mac, "%s.%d", nonce, until)
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// Ticket lets one guest download, and go on after a break, without the password or a second count.
func (v Visit) Ticket() (string, error) {
	nonce, err := randomToken(9)
	if err != nil {
		return "", err
	}
	until := time.Now().Add(shareTicketFor).Unix()
	return fmt.Sprintf("%s.%d.%s", nonce, until, v.sign(nonce, until)), nil
}

type shareUse struct {
	left  int64
	until time.Time
}

var shareUses = struct {
	mu   sync.Mutex
	list map[string]*shareUse
}{list: map[string]*shareUse{}}

// Redeem admits a request that carries a ticket. The first one counts as a download; later ones are
// the same download going on, until several times the file has been sent.
func (s *FileShareService) Redeem(token, ticket string) (Visit, string, error) {
	var row model.FileShare
	if err := database.GetDB().Where("token = ?", token).Limit(1).Find(&row).Error; err != nil || row.Id == 0 || row.Straight {
		return Visit{}, "", ErrShareGone
	}
	v := Visit{row}
	parts := strings.Split(ticket, ".")
	if len(parts) != 3 {
		return Visit{}, "", ErrShareGone
	}
	until, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || until < shareNow() || !hmac.Equal([]byte(v.sign(parts[0], until)), []byte(parts[2])) || (row.ExpiresAt != 0 && row.ExpiresAt <= shareNow()) {
		return Visit{}, "", ErrShareGone
	}
	shareUses.mu.Lock()
	defer shareUses.mu.Unlock()
	for k, u := range shareUses.list {
		if time.Now().After(u.until) {
			delete(shareUses.list, k)
		}
	}
	if u := shareUses.list[parts[0]]; u != nil {
		if u.left <= 0 {
			return Visit{}, "", ErrShareGone
		}
		return v, parts[0], nil
	}
	// One statement, so two guests can't both take the last download.
	done := database.GetDB().Model(&model.FileShare{}).
		Where("id = ? AND (max_downloads = 0 OR downloads < max_downloads)", row.Id).
		UpdateColumn("downloads", gorm.Expr("downloads + 1"))
	if done.Error != nil || done.RowsAffected != 1 {
		return Visit{}, "", ErrShareGone
	}
	shareUses.list[parts[0]] = &shareUse{left: 3*row.Size + 64<<20, until: time.Unix(until, 0)}
	return v, parts[0], nil
}

// Sent takes what a download used off its ticket.
func (s *FileShareService) Sent(use string, bytes int64) {
	shareUses.mu.Lock()
	defer shareUses.mu.Unlock()
	if u := shareUses.list[use]; u != nil {
		u.left -= bytes
	}
}

// Take is what a guest's download reads, and from which server.
func (v Visit) Take() (string, files.Take) {
	return serverKey(v.row.NodeId), files.Take{Paths: []string{v.row.Path}, Share: true}
}
