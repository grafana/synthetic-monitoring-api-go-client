package model

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
)

const (
	InstanceTypePrometheus = "prometheus"
	InstanceTypeLogs       = "logs"
)

type ResponseError struct {
	Msg string `json:"msg,omitempty"`
	Err error  `json:"err,omitempty"`
}

// ErrorResponse was the old name for ResponseError. We want to keep backwards compatibility.
//
//nolint:errname
type ErrorResponse = ResponseError

type RegistrationInstallRequest struct {
	StackID           int64 `json:"stackId"`
	MetricsInstanceID int64 `json:"metricsInstanceId"`
	LogsInstanceID    int64 `json:"logsInstanceId"`
}

type RegistrationInstallResponse struct {
	AccessToken string             `json:"accessToken"`
	TenantInfo  *TenantDescription `json:"tenantInfo,omitempty"`
}

type TokenCreateResponse struct {
	Msg         string `json:"msg,omitempty"`
	AccessToken string `json:"accessToken"`
}

type TokenDeleteResponse struct {
	Msg string `json:"msg,omitempty"`
}

type TokenRefreshResponse struct {
	Msg         string `json:"msg,omitempty"`
	AccessToken string `json:"accessToken"`
}

type TokenValidateResponse struct {
	Msg     string `json:"msg,omitempty"`
	IsValid bool   `json:"isValid"`
}

// TokenInfo describes one access token of the tenant. It never contains the
// token secret.
//
// Created and LastUsed are Unix seconds, as sent by the API; use CreatedAt and
// LastUsedAt for time.Time values.
type TokenInfo struct {
	ID       string  `json:"id"`
	Created  float64 `json:"created"`
	LastUsed float64 `json:"lastUsed"`
}

// CreatedAt returns the time the token was created.
func (t TokenInfo) CreatedAt() time.Time {
	return unixSeconds(t.Created)
}

// LastUsedAt returns the time the token was last used. It is the zero
// time.Time if the token has never been used.
func (t TokenInfo) LastUsedAt() time.Time {
	return unixSeconds(t.LastUsed)
}

func unixSeconds(s float64) time.Time {
	if s == 0 {
		return time.Time{}
	}

	sec, frac := math.Modf(s)

	return time.Unix(int64(sec), int64(frac*float64(time.Second)))
}

type TenantDescription struct {
	ID             int64          `json:"id"`
	MetricInstance HostedInstance `json:"metricInstance"`
	LogInstance    HostedInstance `json:"logInstance"`
}

type HostedInstance struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type ProbeAddResponse struct {
	Probe synthetic_monitoring.Probe `json:"probe"`
	Token []byte                     `json:"token"`
}

type ProbeDeleteResponse struct {
	Msg     string `json:"msg"`
	ProbeID int64  `json:"probeId"`
}

type ProbeUpdateResponse struct {
	Probe synthetic_monitoring.Probe `json:"probe"`
	Token []byte                     `json:"token,omitempty"`
}

type CheckDeleteResponse struct {
	Msg     string `json:"msg"`
	CheckID int64  `json:"checkId"`
}

type CheckAlert struct {
	Name       string  `json:"name"`
	Threshold  float64 `json:"threshold"`
	Period     string  `json:"period,omitempty"`
	RunbookUrl string  `json:"runbookUrl,omitempty"`
	Created    int64   `json:"created"`
	Modified   int64   `json:"modified"`
}

type CheckAlertWithStatus struct {
	CheckAlert
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Check wraps the protobuf Check type and adds API-only fields that are not
// part of the protobuf definition.
type Check struct {
	synthetic_monitoring.Check
	FolderUid string `json:"folderUid,omitempty"`
}

type CheckWithAlerts struct {
	Check
	Alerts []CheckAlertWithStatus `json:"alerts"`
}

func (e *ResponseError) Error() string {
	switch {
	case e == nil:
		return ""

	case e.Err != nil:
		return fmt.Sprintf(`msg="%s" error="%s"`, e.Msg, e.Err.Error())

	case e.Msg != "":
		return fmt.Sprintf(`msg="%s"`, e.Msg)

	default:
		return ""
	}
}

func (e *ResponseError) MarshalJSON() ([]byte, error) {
	var resp struct {
		Msg string `json:"msg,omitempty"`
		Err string `json:"err,omitempty"`
	}

	if e != nil {
		resp.Msg = e.Msg

		if e.Err != nil {
			resp.Err = e.Err.Error()
		}
	}

	buf, err := json.Marshal(&resp)
	if err != nil {
		// This should never happen.
		return nil, fmt.Errorf("cannot marshal error: %w", err)
	}

	return buf, nil
}
