package origin

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

var errInvalid = errors.New("origin: invalid value")

func SameHost(requestHost, headerOrigin string) bool {
	reqHost, err := hostOfHostPort(requestHost)
	if err != nil {
		return false
	}
	origHost, err := hostOfOrigin(headerOrigin)
	if err != nil {
		return false
	}
	return reqHost == origHost
}

func hostOfHostPort(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errInvalid
	}
	if i := strings.IndexByte(value, ':'); i >= 0 {
		host, _, err := net.SplitHostPort(value)
		if err != nil {
			return "", err
		}
		return host, nil
	}
	return value, nil
}

func hostOfOrigin(headerOrigin string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(headerOrigin))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errInvalid
	}
	if u.Host == "" {
		return "", errInvalid
	}
	if u.Path != "" && u.Path != "/" {
		return "", errInvalid
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		return u.Host, nil
	}
	return host, nil
}
