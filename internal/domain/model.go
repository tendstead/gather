package domain

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func ID() string { var b [16]byte; _, _ = rand.Read(b[:]); return hex.EncodeToString(b[:]) }

type User struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	DefaultRecipeID string   `json:"default_recipe_id,omitempty"`
	Levels          []string `json:"levels,omitempty"`
}
type Recipe struct {
	ID               string   `json:"id"`
	UserID           string   `json:"user_id"`
	Name             string   `json:"name"`
	Mode             string   `json:"mode"`
	AudioFormat      string   `json:"audio_format"`
	AudioQuality     int      `json:"audio_quality"`
	Destination      string   `json:"destination"`
	FilenameTemplate string   `json:"filename_template"`
	EmbedThumbnail   bool     `json:"embed_thumbnail"`
	EmbedMetadata    bool     `json:"embed_metadata"`
	ArtistTemplate   string   `json:"artist_template"`
	TitleTemplate    string   `json:"title_template"`
	CleanupRules     []string `json:"cleanup_rules"`
	Archived         bool     `json:"-"`
}
type Root struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path,omitempty"`
	Available bool   `json:"available"`
	Writable  bool   `json:"writable"`
	Device    uint64 `json:"-"`
}
type Subscription struct {
	Revision       uint64          `json:"revision"`
	ReviewExisting bool            `json:"review_existing,omitempty"`
	ID             string          `json:"id"`
	UserID         string          `json:"user_id"`
	Name           string          `json:"name"`
	URL            string          `json:"url"`
	RecipeID       string          `json:"recipe_id"`
	Content        string          `json:"content"`
	Interval       string          `json:"interval"`
	Mode           string          `json:"mode"`
	Initial        string          `json:"initial"`
	Since          string          `json:"since,omitempty"`
	Paused         bool            `json:"paused"`
	NextCheck      *time.Time      `json:"next_check,omitempty"`
	LastCheck      *time.Time      `json:"last_check,omitempty"`
	Error          string          `json:"error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	Baseline       bool            `json:"baseline"`
	Checking       bool            `json:"checking"`
	Seen           map[string]bool `json:"seen"`
}
type MediaItem struct {
	ID         string  `json:"id"`
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Uploader   string  `json:"uploader,omitempty"`
	Artist     string  `json:"artist,omitempty"`
	Track      string  `json:"track,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	Thumbnail  string  `json:"thumbnail,omitempty"`
	Kind       string  `json:"kind,omitempty"`
	Filesize   int64   `json:"filesize,omitempty"`
	Existing   bool    `json:"existing,omitempty"`
	UploadDate string  `json:"upload_date,omitempty"`
}
type InboxItem struct {
	MediaItem
	SourceID       string `json:"source_id,omitempty"`
	SubscriptionID string `json:"subscription_id"`
	UserID         string `json:"user_id"`
	Status         string `json:"status"`
}
type Job struct {
	ErrorCode      string    `json:"error_code,omitempty"`
	FailureStage   string    `json:"failure_stage,omitempty"`
	AllowDuplicate bool      `json:"allow_duplicate,omitempty"`
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	URL            string    `json:"url"`
	Title          string    `json:"title,omitempty"`
	RecipeID       string    `json:"recipe_id"`
	State          string    `json:"state"`
	Progress       float64   `json:"progress"`
	Error          string    `json:"error,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	Mode           string    `json:"mode"`
	Filename       string    `json:"filename,omitempty"`
	FileID         string    `json:"file_id,omitempty"`
	Bytes          int64     `json:"bytes,omitempty"`
	Recipe         Recipe    `json:"snapshot"`
	Keep           bool      `json:"keep"`
	ReplaceID      string    `json:"replace_id,omitempty"`
	Attempts       int       `json:"attempts"`
	ToolVersion    string    `json:"tool_version,omitempty"`
}
type File struct {
	PathHistory []string   `json:"path_history,omitempty"`
	ModifiedAt  time.Time  `json:"modified_at,omitempty"`
	ID          string     `json:"id"`
	SourceID    string     `json:"source_id,omitempty"`
	SourceURL   string     `json:"source_url,omitempty"`
	RecipeID    string     `json:"recipe_id,omitempty"`
	Title       string     `json:"title"`
	Artist      string     `json:"artist,omitempty"`
	Filename    string     `json:"filename"`
	Path        string     `json:"path"`
	RootID      string     `json:"root_id"`
	Size        int64      `json:"size"`
	Status      string     `json:"status"`
	Duration    float64    `json:"duration,omitempty"`
	Temporary   bool       `json:"temporary"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Hash        string     `json:"hash,omitempty"`
	CompletedAt time.Time  `json:"completed_at"`
}
type Notification struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	Level          string    `json:"level"`
	Message        string    `json:"message"`
	CreatedAt      time.Time `json:"created_at"`
	Read           bool      `json:"read"`
	JobID          string    `json:"job_id,omitempty"`
	SubscriptionID string    `json:"subscription_id,omitempty"`
	EventKey       string    `json:"event_key"`
}
type ToolStatus struct {
	Version    string     `json:"version"`
	Channel    string     `json:"channel"`
	Updating   bool       `json:"updating"`
	LastUpdate *time.Time `json:"last_update,omitempty"`
	Error      string     `json:"error,omitempty"`
}
type Discovery struct {
	ID       string      `json:"id"`
	UserID   string      `json:"user_id"`
	URL      string      `json:"url"`
	State    string      `json:"state"`
	Items    []MediaItem `json:"items"`
	Playlist bool        `json:"playlist"`
	Error    string      `json:"error,omitempty"`
}
type State struct {
	ScanRequested   bool                `json:"scan_requested"`
	Users           []User              `json:"users"`
	Recipes         []Recipe            `json:"recipes"`
	Subscriptions   []Subscription      `json:"subscriptions"`
	Inbox           []InboxItem         `json:"inbox"`
	Jobs            []Job               `json:"jobs"`
	Files           []File              `json:"files"`
	Notifications   []Notification      `json:"notifications"`
	Tools           ToolStatus          `json:"tools"`
	Discoveries     []Discovery         `json:"discoveries"`
	Idempotency     map[string][]string `json:"idempotency"`
	ArchivedRecipes map[string]bool     `json:"archived_recipes"`
	Journals        map[string]Journal  `json:"journals"`
}
type Journal struct {
	OldFile *File  `json:"old_file,omitempty"`
	JobID   string `json:"job_id"`
	Staged  string `json:"staged"`
	Target  string `json:"target"`
	Backup  string `json:"backup,omitempty"`
	File    File   `json:"file"`
	OldID   string `json:"old_id,omitempty"`
	Phase   string `json:"phase"`
}

func NewState() State {
	return State{Users: []User{}, Recipes: []Recipe{}, Subscriptions: []Subscription{}, Inbox: []InboxItem{}, Jobs: []Job{}, Files: []File{}, Notifications: []Notification{}, Discoveries: []Discovery{}, Idempotency: map[string][]string{}, ArchivedRecipes: map[string]bool{}, Journals: map[string]Journal{}, Tools: ToolStatus{Channel: "nightly", Version: "unavailable"}}
}
func (s *State) Notify(user, level, message, event, job, sub string) {
	for _, n := range s.Notifications {
		if n.EventKey == event {
			return
		}
	}
	s.Notifications = append(s.Notifications, Notification{ID: ID(), UserID: user, Level: level, Message: message, EventKey: event, JobID: job, SubscriptionID: sub, CreatedAt: time.Now().UTC()})
}
func (s *State) RecipeFor(id, user string) (Recipe, bool) {
	for _, r := range s.Recipes {
		if r.ID == id && r.UserID == user && !s.ArchivedRecipes[id] {
			return r, true
		}
	}
	return Recipe{}, false
}
