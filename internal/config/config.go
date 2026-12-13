package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/polarfoxDev/marina/internal/helpers"
	"github.com/polarfoxDev/marina/internal/model"
	"gopkg.in/yaml.v3"
)

// Config represents the complete configuration file
type Config struct {
	Instances    []BackupInstance `yaml:"instances"`
	Retention    string           `yaml:"retention,omitempty"`    // Global default retention
	StopAttached *bool            `yaml:"stopAttached,omitempty"` // Global default stopAttached
	Timeout      string           `yaml:"timeout,omitempty"`      // Global default backend timeout (e.g., "5m", "30s")
	DBPath       string           `yaml:"dbPath,omitempty"`       // Database path (default: "/var/lib/marina/marina.db")
	APIPort      string           `yaml:"apiPort,omitempty"`      // API server port (default: "8080")
	CorsOrigins  []string         `yaml:"corsOrigins,omitempty"`  // Additional CORS origins for API server
	NodeName     string           `yaml:"nodeName,omitempty"`     // Optional custom node name (defaults to hostname)
	AuthPassword string           `yaml:"authPassword,omitempty"` // Optional authentication password for API access
	Peers        []string         `yaml:"peers,omitempty"`        // Optional peer API URLs for federation (e.g., "http://marina-node2:8080")
}

// S3Config configures the S3-compatible destination for a backup instance.
// This is the only supported storage backend other than a custom image.
type S3Config struct {
	Endpoint        string `yaml:"endpoint"`         // host[:port], no scheme, e.g. "fsn1.your-objectstorage.com"
	Region          string `yaml:"region,omitempty"` // e.g. "fsn1", "us-east-1"
	Bucket          string `yaml:"bucket"`           // bucket name (must already exist)
	Prefix          string `yaml:"prefix,omitempty"` // optional key prefix within the bucket
	AccessKeyID     string `yaml:"accessKeyId"`
	SecretAccessKey string `yaml:"secretAccessKey"`
	UseSSL          *bool  `yaml:"useSSL,omitempty"`         // default true
	ForcePathStyle  bool   `yaml:"forcePathStyle,omitempty"` // default false; set true for MinIO and most non-AWS S3-compatible services
}

// EncryptionConfig configures optional end-to-end encryption of backup
// archives. If Password is empty, archives are stored unencrypted.
type EncryptionConfig struct {
	Password string `yaml:"password,omitempty"`
}

// BackupInstance represents a backup instance configuration
type BackupInstance struct {
	ID           string              `yaml:"id"`
	S3           *S3Config           `yaml:"s3,omitempty"`           // S3-compatible destination (mutually exclusive with customImage)
	CustomImage  string              `yaml:"customImage,omitempty"`  // Custom Docker image for backup (alternative to S3)
	Encryption   *EncryptionConfig   `yaml:"encryption,omitempty"`   // Optional end-to-end encryption (S3 destinations only)
	Schedule     string              `yaml:"schedule"`               // Cron schedule for this instance's backups
	Retention    string              `yaml:"retention,omitempty"`    // Optional: instance-specific retention (overrides global)
	Timeout      string              `yaml:"timeout,omitempty"`      // Optional: instance-specific backend timeout (overrides global)
	Env          map[string]string   `yaml:"env,omitempty"`          // Environment variables passed to the custom-image backend
	Targets      []TargetConfig      `yaml:"targets,omitempty"`      // List of backup targets (volumes and databases)
	BeforeBackup []model.HookCommand `yaml:"beforeBackup,omitempty"` // Commands to run before backup starts
	AfterBackup  []model.HookCommand `yaml:"afterBackup,omitempty"`  // Commands to run after backup completes
}

// TargetConfig represents a backup target configuration
type TargetConfig struct {
	Volume       string   `yaml:"volume,omitempty"`       // Volume name (mutually exclusive with DB)
	DB           string   `yaml:"db,omitempty"`           // Container name for database (mutually exclusive with Volume)
	Paths        []string `yaml:"paths,omitempty"`        // Paths to backup (for volumes, default: ["/"])
	StopAttached *bool    `yaml:"stopAttached,omitempty"` // Stop containers using volume (for volumes)
	DBKind       string   `yaml:"dbKind,omitempty"`       // Database type: postgres, mysql, mariadb, mongo, redis (auto-detected if not provided)
	DumpArgs     []string `yaml:"dumpArgs,omitempty"`     // Arguments for database dump command
}

// Load reads and parses the config file, expanding environment variables
// and validating the result. Unknown keys are rejected, so a misspelled
// option (e.g. "stopattached") fails loudly instead of being ignored.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	expandEnvInPlace(&cfg)

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config:\n%w", err)
	}

	return &cfg, nil
}

// nameRe matches the names Marina uses in staging paths and S3 object keys
// (instance ids, volume and container names). It is Docker's own rule for
// volume and container names, and keeps "/" and ".." out of those paths.
var nameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// SupportedDBKinds lists the database types Marina can dump.
var SupportedDBKinds = []string{"postgres", "mysql", "mariadb", "mongo"}

// Validate checks the config for mistakes that would otherwise only surface
// at backup time -- or not at all. It reports every problem it finds, not
// just the first.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	if err := validateTimeout(c.Timeout); err != nil {
		add("global timeout: %v", err)
	}
	if err := helpers.ValidateRetention(c.Retention); err != nil {
		add("global retention: %v", err)
	}
	for _, p := range c.Peers {
		if err := validatePeerURL(p); err != nil {
			add("peers: %v", err)
		}
	}

	seenIDs := make(map[string]bool, len(c.Instances))
	for i := range c.Instances {
		inst := &c.Instances[i]

		label := fmt.Sprintf("instance %q", inst.ID)
		switch {
		case inst.ID == "":
			label = fmt.Sprintf("instance #%d", i+1)
			add("%s: id is required", label)
		case !nameRe.MatchString(inst.ID):
			add("%s: id may only contain letters, digits, '_', '.' and '-' and must start with a letter or digit", label)
		case seenIDs[inst.ID]:
			add("%s: duplicate id", label)
		}
		seenIDs[inst.ID] = true

		hasS3 := inst.S3 != nil
		hasCustomImage := inst.CustomImage != ""
		if hasS3 && hasCustomImage {
			add("%s: cannot specify both 's3' and 'customImage'", label)
		}
		if !hasS3 && !hasCustomImage {
			add("%s: must specify either 's3' or 'customImage'", label)
		}

		if hasS3 {
			if inst.S3.Endpoint == "" {
				add("%s: s3.endpoint is required", label)
			} else if strings.Contains(inst.S3.Endpoint, "://") || strings.Contains(inst.S3.Endpoint, "/") {
				add("%s: s3.endpoint must be host[:port] without scheme or path (use s3.useSSL to choose http/https), got %q", label, inst.S3.Endpoint)
			}
			if inst.S3.Bucket == "" {
				add("%s: s3.bucket is required", label)
			}
			if inst.S3.AccessKeyID == "" {
				add("%s: s3.accessKeyId is required", label)
			}
			if inst.S3.SecretAccessKey == "" {
				add("%s: s3.secretAccessKey is required", label)
			}
		}
		if !hasS3 && inst.Encryption != nil {
			add("%s: encryption is only supported for s3 destinations", label)
		}
		if hasS3 && len(inst.Env) > 0 {
			add("%s: env is only used by customImage destinations", label)
		}
		if inst.Encryption != nil && inst.Encryption.Password == "" {
			add("%s: encryption.password is empty (if it comes from an environment variable, check that it is set; omit the encryption block to store archives unencrypted)", label)
		}

		if inst.Schedule == "" {
			add("%s: schedule is required", label)
		} else if err := helpers.ValidateCron(inst.Schedule); err != nil {
			add("%s: schedule: %v", label, err)
		}
		if err := validateTimeout(inst.Timeout); err != nil {
			add("%s: timeout: %v", label, err)
		}
		if err := helpers.ValidateRetention(inst.Retention); err != nil {
			add("%s: %v", label, err)
		}

		if len(inst.Targets) == 0 {
			add("%s: at least one target is required", label)
		}
		seenTargets := make(map[string]bool, len(inst.Targets))
		for j, target := range inst.Targets {
			tlabel := fmt.Sprintf("%s target #%d", label, j+1)
			hasVolume := target.Volume != ""
			hasDB := target.DB != ""
			switch {
			case hasVolume && hasDB:
				add("%s: cannot specify both 'volume' and 'db' in the same target", tlabel)
				continue
			case !hasVolume && !hasDB:
				add("%s: must specify either 'volume' or 'db' (if it comes from an environment variable, check that it is set)", tlabel)
				continue
			}

			kind, name := "volume", target.Volume
			if hasDB {
				kind, name = "db", target.DB
			}
			tlabel = fmt.Sprintf("%s target %s:%s", label, kind, name)
			if !nameRe.MatchString(name) {
				add("%s: %s name may only contain letters, digits, '_', '.' and '-' and must start with a letter or digit", tlabel, kind)
			}
			if seenTargets[kind+":"+name] {
				add("%s: duplicate target", tlabel)
			}
			seenTargets[kind+":"+name] = true

			if hasVolume {
				if target.DBKind != "" || len(target.DumpArgs) > 0 {
					add("%s: dbKind and dumpArgs only apply to db targets", tlabel)
				}
				for _, p := range target.Paths {
					if p == "" {
						add("%s: paths must not contain empty entries", tlabel)
					} else if slices.Contains(strings.Split(p, "/"), "..") {
						add("%s: path %q must not contain '..'", tlabel, p)
					}
				}
			} else {
				if len(target.Paths) > 0 || target.StopAttached != nil {
					add("%s: paths and stopAttached only apply to volume targets", tlabel)
				}
				if target.DBKind != "" && !slices.Contains(SupportedDBKinds, strings.ToLower(target.DBKind)) {
					add("%s: unsupported dbKind %q (supported: %s)", tlabel, target.DBKind, strings.Join(SupportedDBKinds, ", "))
				}
			}
		}

		for j, hook := range inst.BeforeBackup {
			if err := validateHook(hook); err != nil {
				add("%s beforeBackup #%d: %v", label, j+1, err)
			}
		}
		for j, hook := range inst.AfterBackup {
			if err := validateHook(hook); err != nil {
				add("%s afterBackup #%d: %v", label, j+1, err)
			}
		}
	}

	return errors.Join(errs...)
}

func validateTimeout(s string) error {
	if s == "" {
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("%q is not a duration (e.g. \"30s\", \"10m\", \"1h\")", s)
	}
	if d <= 0 {
		return fmt.Errorf("%q must be positive", s)
	}
	return nil
}

func validatePeerURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not an http(s) URL like http://marina-node2:8080", s)
	}
	if u.Path != "" && u.Path != "/" || u.RawQuery != "" {
		return fmt.Errorf("%q must not contain a path or query", s)
	}
	return nil
}

func validateHook(h model.HookCommand) error {
	switch {
	case h.Container != "" && h.Image != "":
		return fmt.Errorf("cannot specify both 'container' and 'image'")
	case h.Container == "" && h.Image == "":
		return fmt.Errorf("must specify either 'container' or 'image'")
	case strings.TrimSpace(h.Command) == "":
		return fmt.Errorf("command is required")
	}
	return nil
}

// expandEnvInPlace walks every string, []string, and map[string]string
// field reachable from cfg and expands ${VAR}/$VAR references in place.
// Using reflection here (rather than a hand-maintained field-by-field list)
// means every current and future config field gets env expansion "for
// free" -- the previous field-by-field approach had already drifted out of
// sync with the schema (see HookCommand fields, which it never touched).
func expandEnvInPlace(cfg *Config) {
	walkExpand(reflect.ValueOf(cfg))
}

func walkExpand(v reflect.Value) {
	if !v.IsValid() {
		return
	}

	switch v.Kind() {
	case reflect.Ptr:
		if !v.IsNil() {
			walkExpand(v.Elem())
		}

	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).PkgPath != "" {
				continue // unexported field
			}
			walkExpand(v.Field(i))
		}

	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkExpand(v.Index(i))
		}

	case reflect.Map:
		if v.IsNil() {
			return
		}
		for _, key := range v.MapKeys() {
			val := v.MapIndex(key)
			if val.Kind() == reflect.String {
				v.SetMapIndex(key, reflect.ValueOf(expandEnv(val.String())))
			} else {
				// Rare (no map[string]struct{...} fields today), but walk
				// it anyway rather than silently skipping.
				walkExpand(val)
			}
		}

	case reflect.String:
		if v.CanSet() {
			v.SetString(expandEnv(v.String()))
		}
	}
}

// expandEnv expands environment variable references in the format ${VAR} or $VAR
func expandEnv(s string) string {
	// Match ${VAR} or $VAR patterns
	re := regexp.MustCompile(`\$\{([^}]+)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
	return re.ReplaceAllStringFunc(s, func(match string) string {
		// Extract variable name
		var varName string
		if match[1] == '{' {
			varName = match[2 : len(match)-1] // ${VAR}
		} else {
			varName = match[1:] // $VAR
		}
		// Return environment variable value or empty string if not set
		return os.Getenv(varName)
	})
}

// GetDestination returns a destination by ID
func (c *Config) GetDestination(id string) (*BackupInstance, error) {
	// IMPORTANT: must return pointer to slice element, not loop variable copy.
	for i := range c.Instances {
		if c.Instances[i].ID == id {
			return &c.Instances[i], nil
		}
	}
	return nil, fmt.Errorf("destination %q not found in config", id)
}
