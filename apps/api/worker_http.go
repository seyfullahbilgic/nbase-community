package main

import (
	"errors"
	"net/http"
	"time"
)

func doWorkerRequest(req *http.Request, timeout time.Duration) (*http.Response, error) {
	if req.URL.Scheme != "http" || req.URL.Host != "docker-worker:8090" || req.URL.User != nil {
		return nil, errors.New("invalid worker request destination")
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: internalServiceTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client.Do(req)
}
