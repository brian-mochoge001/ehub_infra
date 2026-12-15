package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidInput      = errors.New("invalid identity request")
	ErrNotFound          = errors.New("identity record not found")
	ErrVerificationOpen  = errors.New("an identity verification is already pending")
	ErrProfileIncomplete = errors.New("set your account first and last name before verifying your ID")
	ErrEvidenceMissing   = errors.New("front and selfie evidence are required")
	ErrEvidenceInvalid   = errors.New("evidence does not belong to this user or is already linked")
	ErrNameMismatch      = errors.New("the name on the ID does not match the account name")
	ErrNotAdult          = errors.New("the ID holder is under 18")
	ErrIDExpired         = errors.New("the ID has expired")
	ErrIDAlreadyUsed     = errors.New("this national ID is already verified on another account")
	ErrNotEligible       = errors.New("liquor ordering requires an approved national ID verification")
	ErrInvalidDecision   = errors.New("decision must be approved or rejected")
)

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
	StatusCancelled  = "cancelled"
	StatusExpired    = "expired"
	StatusSuperseded = "superseded"

	DocumentNationalID = "national_id"
	DocumentPassport   = "passport"
	DocumentAlienID    = "alien_id"

	EvidenceFront  = "front"
	EvidenceBack   = "back"
	EvidenceSelfie = "selfie"

	ProviderManual = "manual"
)

// AccountProfile is the auth-owned account name used for matching. The identity
// service never writes users; it snapshots this name for review.
type AccountProfile struct {
	UserID    string
	FirstName string
	LastName  string
}

func (p AccountProfile) FullName() string {
	return strings.TrimSpace(strings.TrimSpace(p.FirstName) + " " + strings.TrimSpace(p.LastName))
}

type Verification struct {
	ID                   string
	UserID               string
	Status               string
	DocumentType         string
	DocumentNumberMasked string
	VerifiedFullName     string
	AccountFullName      string
	NameMatch            bool
	DateOfBirth          *time.Time
	IsAdult              bool
	IDExpiryDate         *time.Time
	ConsentVersion       string
	ConsentAt            time.Time
	Provider             string
	ProviderReference    string
	ReviewedBy           string
	ReviewedAt           *time.Time
	RejectionReason      string
	ReviewNote           string
	VerifiedAt           *time.Time
	ExpiresAt            *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type Evidence struct {
	ID             string
	UserID         string
	VerificationID string
	Kind           string
	ContentType    string
	ByteSize       int64
	SHA256         string
	CreatedAt      time.Time
	DeletedAt      *time.Time
}

type VerificationDetail struct {
	Verification Verification
	Evidence     []Evidence
}

type SubmitInput struct {
	DocumentType     string
	FrontEvidenceID  string
	BackEvidenceID   string
	SelfieEvidenceID string
	ConsentVersion   string
}

type ReviewInput struct {
	Decision        string
	FullName        string
	DocumentNumber  string
	DateOfBirth     string
	IDExpiryDate    string
	RejectionReason string
	ReviewNote      string
}

type Eligibility struct {
	Eligible         bool
	Status           string
	Reason           string
	VerificationID   string
	VerifiedFullName string
	VerifiedAt       *time.Time
	ExpiresAt        *time.Time
}

func NormalizeDocumentType(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case DocumentNationalID, "national id", "national-id", "id":
		return DocumentNationalID, nil
	case DocumentPassport:
		return DocumentPassport, nil
	case DocumentAlienID, "alien id", "alien-id":
		return DocumentAlienID, nil
	default:
		return "", fmt.Errorf("%w: document_type", ErrInvalidInput)
	}
}

func NormalizeEvidenceKind(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case EvidenceFront, "id_front", "front_id":
		return EvidenceFront, nil
	case EvidenceBack, "id_back", "back_id":
		return EvidenceBack, nil
	case EvidenceSelfie, "face", "selfie_image":
		return EvidenceSelfie, nil
	default:
		return "", fmt.Errorf("%w: kind must be front, back or selfie", ErrInvalidInput)
	}
}

// NormalizedName lowercases, strips punctuation and sorts tokens so "Doe John"
// and "John Doe" compare equal while preserving token count.
func NormalizedName(value string) string {
	replacer := strings.NewReplacer(
		".", " ", ",", " ", "-", " ", "_", " ", "'", "", "’", "",
		"(", " ", ")", " ", "/", " ", "\\", " ",
	)
	value = strings.ToLower(replacer.Replace(value))
	tokens := strings.Fields(value)
	sort.Strings(tokens)
	return strings.Join(tokens, " ")
}

func NameMatches(accountName, verifiedName string) bool {
	a := strings.Fields(NormalizedName(accountName))
	b := strings.Fields(NormalizedName(verifiedName))
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if len(a) == 1 || len(b) == 1 {
		return strings.Join(a, " ") == strings.Join(b, " ")
	}
	if strings.Join(a, " ") == strings.Join(b, " ") {
		return true
	}
	return tokenSubset(a, b) || tokenSubset(b, a)
}

func tokenSubset(small, large []string) bool {
	if len(small) > len(large) {
		return false
	}
	set := make(map[string]int, len(large))
	for _, token := range large {
		set[token]++
	}
	for _, token := range small {
		if set[token] == 0 {
			return false
		}
		set[token]--
	}
	return true
}

func IsAdult(dob, now time.Time) bool {
	return !dob.AddDate(18, 0, 0).After(now)
}

func NormalizeDocumentNumber(documentType, value string) (string, error) {
	value = strings.ToUpper(strings.TrimSpace(value))
	value = strings.NewReplacer(" ", "", "-", "").Replace(value)
	if value == "" {
		return "", fmt.Errorf("%w: document number is required", ErrInvalidInput)
	}
	switch documentType {
	case DocumentNationalID:
		if len(value) < 6 || len(value) > 12 || !allDigits(value) {
			return "", fmt.Errorf("%w: national ID number must be 6-12 digits", ErrInvalidInput)
		}
	case DocumentPassport, DocumentAlienID:
		if len(value) < 6 || len(value) > 20 || !allAlphaNumeric(value) {
			return "", fmt.Errorf("%w: document number must be 6-20 letters/digits", ErrInvalidInput)
		}
	default:
		return "", fmt.Errorf("%w: unsupported document type", ErrInvalidInput)
	}
	return value, nil
}

func MaskDocumentNumber(value string) string {
	if len(value) <= 4 {
		return strings.Repeat("*", len(value))
	}
	return strings.Repeat("*", len(value)-4) + value[len(value)-4:]
}

func HashDocumentNumber(pepper, value string) string {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(strings.ToUpper(strings.TrimSpace(value))))
	return hex.EncodeToString(mac.Sum(nil))
}

func ParseDate(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, fmt.Errorf("%w: dates must be YYYY-MM-DD", ErrInvalidInput)
	}
	parsed = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
	return &parsed, nil
}

func DateString(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format("2006-01-02")
}

func TimeString(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func allDigits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func allAlphaNumeric(value string) bool {
	for _, r := range value {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}
