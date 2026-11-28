package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

const AvatarBatchLimit = 8
const avatarByteLimit = 256 << 10

var botPattern = regexp.MustCompile(`^B[A-Z0-9]+$`)
var noAvatar = errors.New("Slack avatar unavailable")

type AvatarAuthor struct {
	User string `json:"user"`
	Bot  string `json:"bot"`
}

func (a AvatarAuthor) Key() string {
	if len(a.User) <= 64 && userPattern.MatchString(a.User) {
		return a.User
	}
	if len(a.Bot) <= 64 && botPattern.MatchString(a.Bot) {
		return a.Bot
	}
	return ""
}

type Avatar [16]string // 4×4 sRGBA pixels, row-major

func (c *Client) Avatar(ctx context.Context, s Session, author AvatarAuthor) (Avatar, error) {
	key := author.Key()
	if key == "" || !s.LoggedIn() {
		return Avatar{}, noAvatar
	}
	if key == author.User {
		out, err := c.requestSession(ctx, http.MethodGet, "/api/users.info?"+url.Values{"user": {key}}.Encode(), "", s)
		if err == nil && out.Member.ID == key && out.Member.Profile.Image48 != "" {
			if face, err := downloadAvatar(ctx, c.images, out.Member.Profile.Image48); err == nil {
				return face, nil
			}
		}
	}
	if len(author.Bot) <= 64 && botPattern.MatchString(author.Bot) {
		out, err := c.requestSession(ctx, http.MethodGet, "/api/bots.info?"+url.Values{"bot": {author.Bot}}.Encode(), "", s)
		if err == nil && out.Bot.ID == author.Bot {
			return downloadAvatar(ctx, c.images, out.Bot.Icons.Image48)
		}
	}
	return Avatar{}, noAvatar
}

func avatarClient() *http.Client {
	return &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func downloadAvatar(ctx context.Context, client *http.Client, raw string) (Avatar, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.User != nil || u.Fragment != "" ||
		(u.Host != "avatars.slack-edge.com" && u.Host != "a.slack-edge.com") {
		return Avatar{}, noAvatar
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Avatar{}, noAvatar
	}
	// CDN requests use a separate client. Never send Slack tokens or cookies.
	res, err := client.Do(req)
	if err != nil {
		return Avatar{}, noAvatar
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > avatarByteLimit {
		return Avatar{}, noAvatar
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, avatarByteLimit+1))
	if err != nil || len(data) > avatarByteLimit {
		return Avatar{}, noAvatar
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 256 || cfg.Height > 256 {
		return Avatar{}, noAvatar
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Avatar{}, noAvatar
	}
	return reduceAvatar(img), nil
}

func reduceAvatar(img image.Image) Avatar {
	var face Avatar
	b := img.Bounds()
	size := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-size)/2, b.Min.Y+(b.Dy()-size)/2
	for y := range 4 {
		for x := range 4 {
			var r, g, blue, a, n uint64
			for iy := y * size / 4; iy < max(y*size/4+1, (y+1)*size/4); iy++ {
				for ix := x * size / 4; ix < max(x*size/4+1, (x+1)*size/4); ix++ {
					pr, pg, pb, pa := img.At(x0+ix, y0+iy).RGBA()
					r, g, blue, a, n = r+uint64(pr), g+uint64(pg), blue+uint64(pb), a+uint64(pa), n+1
				}
			}
			if a == 0 {
				face[y*4+x] = "00000000"
			} else {
				face[y*4+x] = fmt.Sprintf("%02x%02x%02x%02x", r*255/a, g*255/a, blue*255/a, a/257/n)
			}
		}
	}
	return face
}
