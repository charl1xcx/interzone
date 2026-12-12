package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"interzone/internal/config"
)

// MediaUse is what the media store holds: this server's uploads and the
// copies cached from other servers.
type MediaUse struct {
	Local, Remote MediaAges
	Quarantined   int
	Users         []MediaOwner // uploaders, biggest first
	Servers       []MediaOwner // where cached files are from, biggest first
}

// MediaAges is a count and size, and how much of it nobody opened for 30,
// 90 and 365 days.
type MediaAges struct {
	Count                          int
	Bytes, Idle30, Idle90, Idle365 int64
}

// MediaOwner is an uploader or a server and their files.
type MediaOwner struct {
	Name  string
	Count int
	Bytes int64
	Last  time.Time // newest upload, or last opened for a server's
}

// ReadMedia asks the database what the media store holds.
func ReadMedia(ctx context.Context, c *config.Config, login *AdminLogin) (*MediaUse, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "media"})
	if err != nil {
		return nil, err
	}
	return parseMedia(out)
}

func parseMedia(out []byte) (*MediaUse, error) {
	var v struct {
		Local, Remote  []int64
		Quarantined    int
		Users, Servers [][]any
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the media figures: %w", err)
	}
	ages := func(a []int64) MediaAges {
		if len(a) != 5 {
			return MediaAges{}
		}
		return MediaAges{int(a[0]), a[1], a[2], a[3], a[4]}
	}
	owners := func(rows [][]any) []MediaOwner {
		var o []MediaOwner
		for _, r := range rows {
			if len(r) != 4 {
				continue
			}
			name, _ := r[0].(string)
			n, _ := r[1].(float64)
			b, _ := r[2].(float64)
			t, _ := r[3].(float64)
			o = append(o, MediaOwner{Printable(name), int(n), int64(b), msTime(int64(t))})
		}
		return o
	}
	return &MediaUse{Local: ages(v.Local), Remote: ages(v.Remote), Quarantined: v.Quarantined,
		Users: owners(v.Users), Servers: owners(v.Servers)}, nil
}

// mediaCall is an admin API call and the number it says it dealt with.
func mediaCall(ctx context.Context, c *config.Config, login *AdminLogin, req map[string]any, key string) (int, error) {
	out, err := adminCall(ctx, c, login, req)
	if err != nil {
		return 0, err
	}
	var v struct{ Result map[string]any }
	_ = json.Unmarshal(out, &v)
	n, _ := v.Result[key].(float64)
	return int(n), nil
}

// PurgeRemoteMedia deletes the copies of other servers' files nobody has
// opened since before; they're fetched again if someone does.
func PurgeRemoteMedia(ctx context.Context, c *config.Config, login *AdminLogin, before time.Time) (int, error) {
	return mediaCall(ctx, c, login, map[string]any{"op": "call", "method": "POST",
		"path": fmt.Sprintf("/_synapse/admin/v1/purge_media_cache?before_ts=%d", before.UnixMilli())}, "deleted")
}

// DeleteOldUploads deletes this server's own files nobody has opened since
// before, avatars kept. They're gone for good.
func DeleteOldUploads(ctx context.Context, c *config.Config, login *AdminLogin, before time.Time) (int, error) {
	return mediaCall(ctx, c, login, map[string]any{"op": "call", "method": "POST",
		"path": fmt.Sprintf("/_synapse/admin/v1/media/delete?before_ts=%d&keep_profiles=true", before.UnixMilli())}, "total")
}

// QuarantineUserMedia hides every file a user uploaded from everyone.
func QuarantineUserMedia(ctx context.Context, c *config.Config, login *AdminLogin, user string) (int, error) {
	return mediaCall(ctx, c, login, map[string]any{"op": "call", "method": "POST",
		"path": "/_synapse/admin/v1/user/" + url.PathEscape(user) + "/media/quarantine"}, "num_quarantined")
}

// DeleteUserMedia deletes every file a user uploaded.
func DeleteUserMedia(ctx context.Context, c *config.Config, login *AdminLogin, user string) (int, error) {
	return mediaCall(ctx, c, login, map[string]any{"op": "delete_user_media", "user": user}, "total")
}
