// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"errors"
	"fmt"
	"slices"
	"time"

	delegationv1 "github.com/holos-run/api/gen/holos/console/delegation/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var purposeProto = map[Purpose]delegationv1.Purpose{
	PurposeContractWrite:  delegationv1.Purpose_PURPOSE_CONTRACT_WRITE,
	PurposeFirstWrite:     delegationv1.Purpose_PURPOSE_FIRST_WRITE,
	PurposeOwnerChange:    delegationv1.Purpose_PURPOSE_OWNER_CHANGE,
	PurposeContractDelete: delegationv1.Purpose_PURPOSE_CONTRACT_DELETE,
	PurposeClaim:          delegationv1.Purpose_PURPOSE_CLAIM,
	PurposeRelease:        delegationv1.Purpose_PURPOSE_RELEASE,
	PurposeFormWrite:      delegationv1.Purpose_PURPOSE_FORM_WRITE,
	PurposeObjectDelete:   delegationv1.Purpose_PURPOSE_OBJECT_DELETE,
}

// Proto returns the purpose's proto enum, PURPOSE_UNSPECIFIED for a purpose
// that is not known.
func (p Purpose) Proto() delegationv1.Purpose { return purposeProto[p] }

// PurposeFromProto returns the purpose of a proto enum, or an error for
// PURPOSE_UNSPECIFIED and any value that is not known.
func PurposeFromProto(p delegationv1.Purpose) (Purpose, error) {
	for k, v := range purposeProto {
		if v == p {
			return k, nil
		}
	}
	return "", fmt.Errorf("purpose %v is not known", p)
}

var roleProto = map[Role]delegationv1.Role{
	RoleOwner:  delegationv1.Role_ROLE_OWNER,
	RoleEditor: delegationv1.Role_ROLE_EDITOR,
	RoleViewer: delegationv1.Role_ROLE_VIEWER,
}

// Proto returns the role's proto enum, ROLE_UNSPECIFIED for a role that is
// not known.
func (r Role) Proto() delegationv1.Role { return roleProto[r] }

// RoleFromProto returns the role of a proto enum, or an error for
// ROLE_UNSPECIFIED and any value that is not known.
func RoleFromProto(r delegationv1.Role) (Role, error) {
	for k, v := range roleProto {
		if v == r {
			return k, nil
		}
	}
	return "", fmt.Errorf("role %v is not known", r)
}

// Proto returns the object as its proto message.
func (o ObjectRef) Proto() *delegationv1.ObjectRef {
	return &delegationv1.ObjectRef{
		Project:   o.Project,
		Placement: o.Placement,
		ApiGroup:  o.APIGroup,
		Kind:      o.Kind,
		Name:      o.Name,
	}
}

// ObjectRefFromProto returns the object of a proto message. A nil message
// gives the zero ObjectRef.
func ObjectRefFromProto(o *delegationv1.ObjectRef) ObjectRef {
	return ObjectRef{
		Project:   o.GetProject(),
		Placement: o.GetPlacement(),
		APIGroup:  o.GetApiGroup(),
		Kind:      o.GetKind(),
		Name:      o.GetName(),
	}
}

// Proto returns the claims as the proto message that documents them.
func (c Claims) Proto() *delegationv1.Claims {
	return &delegationv1.Claims{
		Issuer:              c.Issuer,
		Audience:            c.Audience,
		Subject:             c.Subject,
		Email:               c.Email,
		EmailVerified:       c.EmailVerified,
		Groups:              slices.Clone(c.Groups),
		Purpose:             c.Purpose.Proto(),
		Object:              c.ObjectRef.Proto(),
		RequestId:           c.RequestID,
		IssueTime:           timestampOrNil(c.IssuedAt),
		ExpireTime:          timestampOrNil(c.Expiry),
		Owners:              slices.Clone(c.Owners),
		OwnersGeneration:    c.OwnersGeneration,
		PlacementGeneration: c.PlacementGeneration,
		Adopt:               c.Adopt,
		Editors:             slices.Clone(c.Editors),
		Viewers:             slices.Clone(c.Viewers),
		DisplayName:         c.DisplayName,
		Description:         c.Description,
		EnabledCapabilities: slices.Clone(c.EnabledCapabilities),
		HostApprovals:       HostApprovalsProto(c.HostApprovals),
		Limits:              LimitRaisesProto(c.Limits),
		Stops:               StopsProto(c.Stops),
		StopLifts:           StopLiftsProto(c.StopLifts),
		ModelShares:         ModelSharesProto(c.ModelShares),
		PathApprovals:       PathApprovalsProto(c.PathApprovals),
		AccessApprovals:     AccessApprovalsProto(c.AccessApprovals),
	}
}

// ClaimsFromProto returns the claims of a proto message. The JWT's ID is
// the request ID, and the times are truncated to whole seconds. It does
// not validate them: call Validate or ValidateShape.
func ClaimsFromProto(m *delegationv1.Claims) (Claims, error) {
	p, err := PurposeFromProto(m.GetPurpose())
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidRecord, err)
	}
	c := Claims{
		Issuer:              m.GetIssuer(),
		Audience:            m.GetAudience(),
		Subject:             m.GetSubject(),
		Email:               m.GetEmail(),
		EmailVerified:       m.GetEmailVerified(),
		Groups:              slices.Clone(m.GetGroups()),
		Purpose:             p,
		ObjectRef:           ObjectRefFromProto(m.GetObject()),
		RequestID:           m.GetRequestId(),
		ID:                  m.GetRequestId(),
		IssuedAt:            unixOrZero(m.GetIssueTime()),
		Expiry:              unixOrZero(m.GetExpireTime()),
		Owners:              slices.Clone(m.GetOwners()),
		OwnersGeneration:    m.GetOwnersGeneration(),
		PlacementGeneration: m.GetPlacementGeneration(),
		Adopt:               m.GetAdopt(),
		Editors:             slices.Clone(m.GetEditors()),
		Viewers:             slices.Clone(m.GetViewers()),
		DisplayName:         m.GetDisplayName(),
		Description:         m.GetDescription(),
		EnabledCapabilities: slices.Clone(m.GetEnabledCapabilities()),
		HostApprovals:       HostApprovalsFromProto(m.GetHostApprovals()),
		Limits:              LimitRaisesFromProto(m.GetLimits()),
		Stops:               StopsFromProto(m.GetStops()),
		StopLifts:           StopLiftsFromProto(m.GetStopLifts()),
		ModelShares:         ModelSharesFromProto(m.GetModelShares()),
		PathApprovals:       PathApprovalsFromProto(m.GetPathApprovals()),
		AccessApprovals:     AccessApprovalsFromProto(m.GetAccessApprovals()),
	}
	return c, nil
}

func timestampOrNil(sec int64) *timestamppb.Timestamp {
	if sec == 0 {
		return nil
	}
	return timestamppb.New(time.Unix(sec, 0))
}

func unixOrZero(t *timestamppb.Timestamp) int64 {
	if t == nil {
		return 0
	}
	return t.AsTime().Truncate(time.Second).Unix()
}

// Reason maps an error of Validate, Verify or MatchesObject to the reason of
// a refused Answer. Any other error, nil included, gives
// REASON_UNSPECIFIED.
func Reason(err error) delegationv1.Answer_Reason {
	switch {
	case err == nil:
		return delegationv1.Answer_REASON_UNSPECIFIED
	case errors.Is(err, ErrExpired):
		return delegationv1.Answer_REASON_RECORD_EXPIRED
	case errors.Is(err, ErrBadSignature):
		return delegationv1.Answer_REASON_BAD_SIGNATURE
	case errors.Is(err, ErrWrongIssuer):
		return delegationv1.Answer_REASON_WRONG_ISSUER
	case errors.Is(err, ErrWrongAudience):
		return delegationv1.Answer_REASON_WRONG_AUDIENCE
	case errors.Is(err, ErrPurposeMismatch):
		return delegationv1.Answer_REASON_PURPOSE_MISMATCH
	case errors.Is(err, ErrObjectMismatch):
		return delegationv1.Answer_REASON_OBJECT_MISMATCH
	case errors.Is(err, ErrCounterStale):
		return delegationv1.Answer_REASON_COUNTER_STALE
	case errors.Is(err, ErrInvalidRecord):
		return delegationv1.Answer_REASON_INVALID_RECORD
	}
	return delegationv1.Answer_REASON_UNSPECIFIED
}
