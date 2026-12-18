package core

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var (
	bearerPattern   = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)
	githubPattern   = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{8,}|github_pat_[A-Za-z0-9_]{8,})\b`)
	queryPattern    = regexp.MustCompile(`(?i)([?&](?:access_token|auth|credential|key|password|secret|token)=)[^&#\s]+`)
	userinfoPattern = regexp.MustCompile(`(?i)(https?://)[^/\s]+@`)
)

const redactionMarker = "[redacted]"

// Redactor holds exact secret values for one command invocation. Keep its
// lifetime scoped to that invocation and register credentials as they are
// resolved, before errors containing provider output are formatted.
type Redactor struct {
	secretValues []string
}

// NewRedactor creates an empty, invocation-scoped redactor.
func NewRedactor() *Redactor {
	return &Redactor{}
}

// NewRedactorFromEnvironment registers values from sensitive-named environment
// variables, following the source-control CLI's established filtering rules.
func NewRedactorFromEnvironment(environ []string) *Redactor {
	redactor := NewRedactor()
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || !sensitiveEnvironmentName(key) {
			continue
		}
		value = strings.TrimSpace(value)
		if redactableEnvironmentValue(value) {
			redactor.AddSecret(value)
		}
	}
	return redactor
}

// AddSecret registers a known credential value for exact-match redaction.
// Empty and duplicate values are ignored.
func (r *Redactor) AddSecret(secret string) {
	if r == nil || secret == "" {
		return
	}
	for _, existing := range r.secretValues {
		if existing == secret {
			return
		}
	}
	r.secretValues = append(r.secretValues, secret)
	sort.Slice(r.secretValues, func(i, j int) bool {
		return len(r.secretValues[i]) > len(r.secretValues[j])
	})
}

// AddSecrets registers multiple known credential values.
func (r *Redactor) AddSecrets(secrets ...string) {
	for _, secret := range secrets {
		r.AddSecret(secret)
	}
}

// Redact masks known values first, then applies the built-in credential
// signatures. Known values are checked longest-first to avoid leaking suffixes
// when one registered secret contains another.
func (r *Redactor) Redact(s string) string {
	if r != nil {
		for _, secret := range r.secretValues {
			s = strings.ReplaceAll(s, secret, redactionMarker)
		}
	}
	return redactPatterns(s)
}

// RedactText removes common credential forms before diagnostics are emitted.
// Callers with resolved credential values should use a scoped Redactor.
func RedactText(s string) string {
	return redactPatterns(s)
}

func redactPatterns(s string) string {
	s = bearerPattern.ReplaceAllString(s, "${1}[redacted]")
	s = githubPattern.ReplaceAllString(s, "[redacted]")
	s = userinfoPattern.ReplaceAllString(s, "${1}[redacted]@")
	return queryPattern.ReplaceAllString(s, "${1}[redacted]")
}

func sensitiveEnvironmentName(name string) bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	for i, word := range words {
		switch word {
		case "token", "secret", "password", "credential", "credentials", "auth":
			return true
		case "private":
			if i+1 < len(words) && words[i+1] == "key" {
				return true
			}
		case "privatekey":
			return true
		}
	}
	return false
}

func redactableEnvironmentValue(value string) bool {
	if len(value) < 8 {
		return false
	}
	switch strings.ToLower(value) {
	case "0", "1", "true", "false", "yes", "no", "on", "off":
		return false
	}
	if strings.IndexFunc(value, unicode.IsSpace) != -1 {
		return true
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "~/") ||
		strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../") {
		return false
	}
	return !windowsPathPattern.MatchString(value)
}

var windowsPathPattern = regexp.MustCompile(`(?i)^[a-z]:[\\/]`)
