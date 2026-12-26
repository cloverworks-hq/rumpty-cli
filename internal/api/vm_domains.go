package api

import (
	"context"
	"net/url"
)

const (
	DomainStatusPending = "pending"
	DomainStatusFailed  = "failed"
)

type VMCustomDomain struct {
	UID             string      `json:"uid"`
	VMUID           string      `json:"vm_uid,omitempty"`
	VMAppUID        string      `json:"vm_app_uid,omitempty"`
	DomainName      string      `json:"domain_name"`
	Status          string      `json:"status"`
	VerificationTXT string      `json:"verification_txt"`
	LastError       string      `json:"last_error,omitempty"`
	CreatedAt       string      `json:"created_at"`
	Wildcard        bool        `json:"wildcard,omitempty"`
	ChallengeTarget string      `json:"challenge_target,omitempty"`
	DNSRecords      []DNSRecord `json:"dns_records,omitempty"`
}

type DNSRecord struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Value   string `json:"value"`
	Purpose string `json:"purpose"`
}

func (c *Client) ListVMCustomDomains(ctx context.Context, workspace, vmUID string) ([]VMCustomDomain, error) {
	domains := []VMCustomDomain{}
	if err := c.getWithOptions(ctx, vmPath(vmUID, "domains"), &domains, workspaceRequestOptions(workspace, "")); err != nil {
		return nil, err
	}
	return domains, nil
}

// VerifyVMCustomDomain checks a custom domain's DNS. When it is right, the
// API queues an operation that puts the domain live; when it is not, the API
// returns an error saying what is missing.
func (c *Client) VerifyVMCustomDomain(ctx context.Context, workspace, vmUID, domainUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	path := vmPath(vmUID, "domains") + "/" + url.PathEscape(domainUID) + "/verify"
	err := c.post(ctx, path, struct{}{}, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// DeleteVMCustomDomain queues removal of a custom domain from a VM.
func (c *Client) DeleteVMCustomDomain(ctx context.Context, workspace, vmUID, domainUID, idempotency string) (VMOperationResult, error) {
	var data VMOperationResult
	path := vmPath(vmUID, "domains") + "/" + url.PathEscape(domainUID)
	err := c.deleteWithOptions(ctx, path, &data, workspaceRequestOptions(workspace, idempotency))
	return data, err
}

// AddVMCustomDomain attaches a custom domain to a VM. The response carries the
// TXT verification value; DNS is checked later by VerifyVMCustomDomain.
func (c *Client) AddVMCustomDomain(ctx context.Context, workspace, vmUID, domainName string) (VMCustomDomain, error) {
	req := struct {
		DomainName string `json:"domain_name"`
	}{DomainName: domainName}
	var data VMCustomDomain
	err := c.post(ctx, vmPath(vmUID, "domains"), req, &data, workspaceRequestOptions(workspace, ""))
	return data, err
}
