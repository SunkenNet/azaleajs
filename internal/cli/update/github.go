package update

import (
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"azaleajs/internal/assets"
)

const (
	maxBodySize   = 10 * 1024 * 1024
	downloadLimit = 1 << 30
)

var apiBase = "https://api.github.com"

var errTooManyRedirects = errors.New("too many redirects")

// ureqError carries the text ureq's Error has, so that chains read as the Rust build's do.
type ureqError struct {
	text  string
	cause error
}

func (e *ureqError) Error() string {
	return e.text
}

func (e *ureqError) Unwrap() error {
	return e.cause
}

func token() (string, bool) {
	for _, name := range []string{"AZALEAJS_GITHUB_TOKEN", "GITHUB_TOKEN", "GH_TOKEN"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value, true
		}
	}
	return "", false
}

type agent struct {
	client *http.Client
}

func newAgent(timeout time.Duration) agent {
	return agent{client: &http.Client{
		Timeout: timeout,
		// ureq drops the token on every redirect, not only on those to another host
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errTooManyRedirects
			}
			request.Header.Del("Authorization")
			return nil
		},
	}}
}

func (a agent) get(target, accept string) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", target, &ureqError{text: "http: invalid uri character", cause: err})
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "azaleajs/"+Version)
	if value, ok := token(); ok {
		request.Header.Set("Authorization", "Bearer "+value)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", target, callError(err))
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return nil, fmt.Errorf("GET %s: %w", target, &ureqError{text: fmt.Sprintf("http status: %d", response.StatusCode)})
	}
	return response, nil
}

func callError(err error) error {
	var urlError *url.Error
	cause := err
	if errors.As(err, &urlError) {
		cause = urlError.Err
	}
	var dnsError *net.DNSError
	var unknownAuthority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	text := ""
	switch {
	case errors.Is(err, errTooManyRedirects):
		text = "too many redirects"
	case isTimeout(err):
		text = "timeout: global"
	case errors.As(err, &dnsError):
		text = "host not found"
	case errors.As(err, &unknownAuthority):
		text = "rustls: invalid peer certificate: UnknownIssuer"
	case errors.As(err, &invalid):
		text = "rustls: invalid peer certificate: " + invalid.Error()
	case errors.As(err, &hostname):
		text = "rustls: invalid peer certificate: " + hostname.Error()
	default:
		text = "io: " + ioText(cause)
	}
	return &ureqError{text: text, cause: err}
}

func isTimeout(err error) bool {
	var netError net.Error
	return errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &netError) && netError.Timeout())
}

func ioText(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return "Peer disconnected"
	case errors.As(err, &errno):
		return assets.IOError(errno).Error()
	default:
		return err.Error()
	}
}

func readLimited(body io.Reader, limit int64) ([]byte, error) {
	bytes, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(bytes)) > limit {
		return nil, &ureqError{text: fmt.Sprintf("the response body is larger than request limit: %d", limit)}
	}
	return bytes, nil
}

// readError gives a body read failure ureq's text. ioPrefix is "io: " where ureq turns the io::Error back into its own
// Error::Io (read_to_string), and empty where the io::Error itself is shown (a reader's read_to_end).
func readError(err error, ioPrefix string) error {
	var ureq *ureqError
	switch {
	case errors.As(err, &ureq):
		return err
	case isTimeout(err):
		return &ureqError{text: "timeout: global", cause: err}
	default:
		return &ureqError{text: ioPrefix + ioText(err), cause: err}
	}
}

func (a agent) release(tag *string) (release, error) {
	var target string
	if tag != nil {
		name := *tag
		if !strings.HasPrefix(name, "v") {
			name = "v" + name
		}
		target = fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiBase, Repo, name)
	} else {
		target = fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, Repo)
	}
	response, err := a.get(target, "application/vnd.github+json")
	if err != nil {
		return release{}, err
	}
	defer response.Body.Close()
	body, err := readLimited(response.Body, maxBodySize)
	if err != nil {
		return release{}, readError(err, "io: ")
	}
	decoded, err := decodeRelease(strings.ToValidUTF8(string(body), "\uFFFD"))
	if err != nil {
		return release{}, fmt.Errorf("parsing %s: %w", target, err)
	}
	return decoded, nil
}

func (a agent) download(item asset) ([]byte, error) {
	response, err := a.get(item.url, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := readLimited(response.Body, downloadLimit)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", item.name, readError(err, ""))
	}
	return body, nil
}
