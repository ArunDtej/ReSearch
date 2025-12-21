package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
)

const (
	allowAPIURL = "https://api.apigate.in/api/allow"
	logAPIURL   = "https://api.apigate.in/api/log"
)

type AllowRequest struct {
	Email     string `json:"email"`
	IPAddress string `json:"ip_address"`
}

type AllowResponse struct {
	Allow  bool   `json:"allow"`
	Status string `json:"status"`
}

type LogRequest struct {
	IPAddress    string `json:"ip_address"`
	Email        string `json:"email"`
	UserAgent    string `json:"user_agent"`
	HTTPMethod   string `json:"http_method"`
	Endpoint     string `json:"endpoint"`
	EventType    string `json:"event_type"`
	ResponseCode int    `json:"response_code"`
	TrackRequest bool   `json:"track_request"`
}

func isAllowed(ctx context.Context, ipAddress string) (bool, error) {
	if !APIGATE_ENABLED {
		return true, nil
	}
	reqBody := AllowRequest{
		Email:     ipAddress,
		IPAddress: ipAddress,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return false, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", allowAPIURL, bytes.NewBuffer(jsonBody))
	if err != nil {
		return false, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", APIGATE_API_KEY)

	resp, err := httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, err
	}

	var allowResp AllowResponse
	if err := json.Unmarshal(body, &allowResp); err != nil {
		return false, err
	}

	fmt.Printf("Data %+v\n", allowResp)

	return allowResp.Allow, nil
}

func logSearchRequest(ipAddress, userAgent, httpMethod, endpoint string) {
	if !APIGATE_ENABLED {
		return
	}
	logReqBody := LogRequest{
		IPAddress:    ipAddress,
		Email:        ipAddress,
		UserAgent:    userAgent,
		HTTPMethod:   httpMethod,
		Endpoint:     endpoint,
		EventType:    "search",
		ResponseCode: 200,
		TrackRequest: true,
	}

	jsonBody, err := json.Marshal(logReqBody)
	if err != nil {
		log.Printf("error marshalling log request: %v", err)
		return
	}

	req, err := http.NewRequest("POST", logAPIURL, bytes.NewBuffer(jsonBody))
	if err != nil {
		log.Printf("error creating log request: %v", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", APIGATE_API_KEY)

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Printf("error sending log request: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("log request failed with status: %s", resp.Status)
	}
}
