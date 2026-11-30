package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/fiatjaf/eventstore/sqlite3"
	"github.com/fiatjaf/khatru"
	"github.com/fiatjaf/khatru/policies"
	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

type config struct {
	Name        string
	Description string
	PubKey      string
	RelayURL    string
	ListenAddr  string
	DBPath      string
	Whitelist   map[string]bool
	RequireAuth bool
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		log.Fatalf("failed to create db directory: %v", err)
	}

	db := &sqlite3.SQLite3Backend{
		DatabaseURL: cfg.DBPath,
	}
	if err := db.Init(); err != nil {
		log.Fatalf("failed to initialize sqlite3: %v", err)
	}

	relay := buildRelay(cfg, db)

	log.Printf("Nostrale starting on %s (public URL: %s, auth required: %v, whitelisted keys: %d)",
		cfg.ListenAddr, cfg.RelayURL, cfg.RequireAuth, len(cfg.Whitelist))

	if err := http.ListenAndServe(cfg.ListenAddr, relay); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func loadConfig() (config, error) {
	whitelist, err := parsePubkeyWhitelist(os.Getenv("WHITELIST_PUBKEYS"))
	if err != nil {
		return config{}, err
	}
	if len(whitelist) == 0 {
		log.Println("WARNING: WHITELIST_PUBKEYS is empty; all pubkeys will be rejected")
	}

	requireAuth := true
	if strings.EqualFold(strings.TrimSpace(os.Getenv("REQUIRE_AUTH")), "false") {
		requireAuth = false
	}

	return config{
		Name:        envOrDefault("RELAY_NAME", "Nostrale"),
		Description: envOrDefault("RELAY_DESCRIPTION", "Private Nostr relay"),
		PubKey:      strings.TrimSpace(os.Getenv("RELAY_PUBKEY")),
		RelayURL:    strings.TrimSpace(os.Getenv("RELAY_URL")),
		ListenAddr:  envOrDefault("LISTEN_ADDR", ":3334"),
		DBPath:      envOrDefault("DB_PATH", "/data/nostrale.db"),
		Whitelist:   whitelist,
		RequireAuth: requireAuth,
	}, nil
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// parsePubkeyWhitelist accepts comma-separated npub1... or 64-char hex pubkeys.
func parsePubkeyWhitelist(raw string) (map[string]bool, error) {
	result := make(map[string]bool)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		hexKey, err := normalizePubkey(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid pubkey %q: %w", entry, err)
		}
		result[hexKey] = true
	}
	return result, nil
}

func normalizePubkey(input string) (string, error) {
	if strings.HasPrefix(input, "npub1") {
		prefix, decoded, err := nip19.Decode(input)
		if err != nil {
			return "", err
		}
		if prefix != "npub" {
			return "", fmt.Errorf("expected npub, got %s", prefix)
		}
		hexKey, ok := decoded.(string)
		if !ok {
			return "", fmt.Errorf("unexpected decoded type for npub")
		}
		return strings.ToLower(hexKey), nil
	}

	if len(input) != 64 {
		return "", fmt.Errorf("hex pubkey must be 64 characters")
	}
	if _, err := hex.DecodeString(input); err != nil {
		return "", fmt.Errorf("invalid hex pubkey: %w", err)
	}
	return strings.ToLower(input), nil
}

func buildRelay(cfg config, db *sqlite3.SQLite3Backend) *khatru.Relay {
	relay := khatru.NewRelay()

	relay.Info.Name = cfg.Name
	relay.Info.Description = cfg.Description
	relay.Info.PubKey = cfg.PubKey
	relay.Info.Software = "https://github.com/CyberPingU/nostrale"
	relay.Info.Version = "0.1.0"

	if cfg.RelayURL != "" {
		relay.ServiceURL = cfg.RelayURL
	}

	relay.StoreEvent = append(relay.StoreEvent, db.SaveEvent)
	relay.QueryEvents = append(relay.QueryEvents, db.QueryEvents)
	relay.CountEvents = append(relay.CountEvents, db.CountEvents)
	relay.DeleteEvent = append(relay.DeleteEvent, db.DeleteEvent)
	relay.ReplaceEvent = append(relay.ReplaceEvent, db.ReplaceEvent)

	policies.ApplySaneDefaults(relay)

	relay.RejectFilter = append(relay.RejectFilter, func(ctx context.Context, filter nostr.Filter) (bool, string) {
		if !cfg.RequireAuth {
			return false, ""
		}
		authed := khatru.GetAuthed(ctx)
		if authed == "" {
			return true, "auth-required: authenticate via NIP-42 to query this relay"
		}
		if !cfg.Whitelist[authed] {
			return true, "restricted: pubkey not whitelisted"
		}
		return false, ""
	})

	relay.RejectEvent = append(relay.RejectEvent, func(ctx context.Context, event *nostr.Event) (bool, string) {
		if cfg.RequireAuth {
			authed := khatru.GetAuthed(ctx)
			if authed == "" {
				return true, "auth-required: authenticate via NIP-42 to publish"
			}
			if !cfg.Whitelist[authed] {
				return true, "restricted: pubkey not whitelisted"
			}
		}

		// Allow events signed by a whitelisted pubkey, or NIP-59/NIP-17 Gift Wraps
		// addressed to a whitelisted recipient.
		if cfg.Whitelist[event.PubKey] || isGiftWrapForWhitelisted(event, cfg.Whitelist) {
			return false, ""
		}
		return true, "restricted: pubkey not whitelisted"
	})

	router := relay.Router()
	router.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(w, "%s - Private Nostr Relay\n", cfg.Name)
	})

	return relay
}

func isGiftWrapForWhitelisted(event *nostr.Event, whitelist map[string]bool) bool {
	if event.Kind != nostr.KindGiftWrap {
		return false
	}
	for _, tag := range event.Tags {
		if len(tag) >= 2 && tag[0] == "p" && whitelist[tag[1]] {
			return true
		}
	}
	return false
}
