package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Is there a newer image? This PC asks the registry itself and only for the checksum, so
// nothing is downloaded and the managed PC has nothing to do.

// The names of the images come from the managed PC. It must not be able to send this one to
// addresses in the home network, neither directly nor by a redirect.
var imageClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 5 {
			return errors.New("redirect refused")
		}
		return nil
	},
	Transport: &http.Transport{
		ForceAttemptHTTP2: true,
		DialContext: (&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			return publicAddress(address)
		}}).DialContext,
	},
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

func publicAddress(address string) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if ip := a.Addr().Unmap(); !ip.IsGlobalUnicast() || ip.IsPrivate() || carrierNAT.Contains(ip) {
		return errors.New("not a public address: " + address)
	}
	return nil
}

// imageRef splits the name of an image: registry, repository and tag. ok = false: it means
// one certain image, there cannot be a newer one.
func imageRef(image string) (registry, repo, tag string, ok bool) {
	if strings.Contains(image, "@") || strings.HasPrefix(image, "sha256:") {
		return "", "", "", false
	}
	registry, repo, found := strings.Cut(image, "/")
	if !found || !strings.ContainsAny(registry, ".:") && registry != "localhost" {
		registry, repo = "docker.io", image
	}
	tag = "latest"
	if i := strings.LastIndexByte(repo, ':'); i >= 0 {
		repo, tag = repo[:i], repo[i+1:]
	}
	if registry == "docker.io" || registry == "index.docker.io" {
		if registry = "registry-1.docker.io"; !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	return registry, repo, tag, repo != "" && tag != ""
}

var challenge = regexp.MustCompile(`([a-z]+)="([^"]*)"`)

func imageDigest(ctx context.Context, image string) (string, error) {
	registry, repo, tag, ok := imageRef(image)
	if !ok {
		return "", errors.New(image)
	}
	ask := func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+registry+"/v2/"+repo+"/manifests/"+url.PathEscape(tag), nil)
		if err != nil {
			return nil, err
		}
		for _, t := range []string{"application/vnd.oci.image.index.v1+json", "application/vnd.docker.distribution.manifest.list.v2+json",
			"application/vnd.oci.image.manifest.v1+json", "application/vnd.docker.distribution.manifest.v2+json"} {
			req.Header.Add("Accept", t)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := imageClient.Do(req)
		if err == nil {
			res.Body.Close()
		}
		return res, err
	}
	res, err := ask("")
	if err == nil && res.StatusCode == http.StatusUnauthorized { // public images also want a token
		var token string
		if token, err = imageToken(ctx, res.Header.Get("WWW-Authenticate"), repo); err == nil {
			res, err = ask(token)
		}
	}
	if err != nil {
		return "", err
	}
	if d := res.Header.Get("Docker-Content-Digest"); res.StatusCode == http.StatusOK && d != "" {
		return d, nil
	}
	return "", errors.New(res.Status)
}

func imageToken(ctx context.Context, header, repo string) (string, error) {
	v := map[string]string{}
	for _, m := range challenge.FindAllStringSubmatch(header, -1) {
		v[m[1]] = m[2]
	}
	u, err := url.Parse(v["realm"])
	if err != nil || u.Scheme != "https" {
		return "", errors.New(header)
	}
	q := u.Query()
	q.Set("service", v["service"])
	q.Set("scope", "repository:"+repo+":pull")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	res, err := imageClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var t struct {
		Token  string `json:"token"`
		Access string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t); err != nil {
		return "", err
	}
	if t.Token == "" {
		t.Token = t.Access
	}
	return t.Token, nil
}

// FindNewer marks the containers with a newer image. unknown names the images nobody could
// tell about, e.g. because their registry wants a password.
func FindNewer(ctx context.Context, list []Container) (unknown []string) {
	type answer struct {
		digest string
		err    error
	}
	found := map[string]*answer{}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for _, c := range list {
		if _, _, _, ok := imageRef(c.Image); !ok || len(c.Digests) == 0 || found[c.Image] != nil {
			continue
		}
		a := &answer{}
		found[c.Image] = a
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			a.digest, a.err = imageDigest(ctx, c.Image)
		})
	}
	wg.Wait()
	for i, c := range list {
		a := found[c.Image]
		if a == nil {
			continue
		}
		if a.err != nil {
			if !slices.Contains(unknown, c.Image) {
				unknown = append(unknown, c.Image)
			}
			continue
		}
		list[i].Newer = !slices.ContainsFunc(c.Digests, func(d string) bool { return strings.HasSuffix(d, "@"+a.digest) })
	}
	return unknown
}
