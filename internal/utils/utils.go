package utils

import (
	"net/url"
	"strings"
)

func GetDomain(urlStr string) (string, error) {
	parsed, err := url.Parse(urlStr)
	if err != nil {
		return "", err
	}
	host := parsed.Hostname()
	return strings.TrimPrefix(host, "www."), nil
}
