# api

The public contracts of Holos: the protobuf definitions, and the Go and
Connect code generated from them. The repository holds four packages:

- `holos.api.v1`, the Holos API, which the platform serves.
- `holos.console.v1`, the Holos Console, the hosted service at
  `console.holos.build` and each organization's `<org>.holos.build`, and
  the agent that reports usage to it from a customer's cluster. It was
  `holos.dashboard.v1` before v0.7.0.
- `holos.console.provisioning.v1`, the console's private service for the
  provisioning helper in `holos-provision`. The console serves it only over
  Fly's private network, never on a public host.
- `holos.console.delegation.v1`, the delegation record: the one record that
  travels from the console to a cluster and says who asked. It is plain
  messages and no service, beside the Go package `delegation`, which signs
  and verifies the record.

All four follow the Google [AIPs](https://google.aip.dev), and the first
two are resource-oriented. The servers that implement them are
separate, private programs. This repository holds only the contracts, so the
public `holos` CLI, the agent and any other client or provider can build
against them.

## holos.api.v1 resources

| Resource | Name | Methods |
|---|---|---|
| Organization | `organizations/{organization}` | Get, List, Create, Delete |
| Project | `projects/{project}` | Get, List, Update (`parent` only) |
| Capability | `projects/{project}/capabilities/{capability}` | Get, List |
| ObjectType | `projects/{project}/objectTypes/{object_type}` | Get |
| CapabilityObject | `projects/{project}/objectTypes/{object_type}/capabilityObjects/{capability_object}` | Get, List, Create, Update, Delete, ReadCapabilityObjectLogs |
| StaticSite | `projects/{project}/staticSites/{static_site}` | Get, List, StartStaticSiteUpload, Delete, AddStaticSiteViewer, RemoveStaticSiteViewer |

The API held stacks, layers, kinds, and Postgres, Valkey and bucket instances
before v0.55.0. The capabilities of a cluster took their place, and
`CapabilityObjectService` makes the objects of each. The names that went are
not used again: `TestRetiredNames` in `contracts/` holds the list.

A static site is a set of files, `index.html` among them, of at most 1 MiB in
all, served at a private address to the project's members and to the people
in its `viewers`. The files are not part of `StaticSite`, and no method
returns them.

A publish takes two calls, so that the files never pass through a model.
`StartStaticSiteUpload` returns a URL that publishes to one site, once, for a
few minutes. A program then posts the files, each a path and its bytes, to
that URL, which is the RPC `StaticSiteUploadService.UploadStaticSite`. The URL
is that service's only credential, and no other method takes the content of a
file. The upload holds the call until the site is live and stored, and
returns the `StaticSite` and not an operation, since the files are kept
nowhere to finish the publish from later. A client whose upload was cut off
reads the site with `GetStaticSite`. Viewers are added and removed one at a
time.

A capability is something the cluster offers to its projects, such as static
sites. Each says whether the project can use it, the reasons when it cannot,
and who to ask. `GetCapability` also returns the instructions the platform
team wrote for one that has no methods of its own.

`CapabilityObjectService` makes, changes, deletes and reads the objects of any
such capability, a database or a workload for example, and reads a workload's
log. The types are the `object_types` of the capability, each named by its
resource and API group, such as `databases.capabilities.holos.run`, and
`GetObjectType` returns the schema that the cluster publishes. An object is its
`spec` and its `status`, and nothing else of its metadata. A type that no
capability of the cluster offers is not found, and the content of a Secret is
never returned. The cluster checks each call as it checks the same person's
`kubectl`.

The comments of the methods and requests in `static_site.proto`,
`capability.proto` and `capability_object.proto` are also the tool descriptions an MCP client reads.

## holos.console.v1 resources

| Resource | Name | Methods |
|---|---|---|
| Organization | `organizations/{organization}` | Get, List, Create (staff) |
| Cluster | `organizations/{organization}/clusters/{cluster}` | Get, List, Create, Delete, UnmanageCluster, ConfirmClusterConnector |
| ClaimPolicy | `organizations/{organization}/clusters/{cluster}/claimPolicy`, a singleton | Get, read only |
| Capability | `organizations/{organization}/clusters/{cluster}/capabilities/{capability}` | Get, List, EnableCapability and DisableCapability (an owner of the project they name) |
| GitProject | `organizations/{organization}/clusters/{cluster}/gitProjects/{git_project}` | Get, List, read only |
| ProjectObject | no name of its own: read by its project on a cluster | QueryProjectObjects (the project's members) |
| ProjectLimit | no name of its own: read by its project on a cluster | QueryProjectLimits (the project's members), ChangeProjectLimits (an owner of the project claimed in the console) |
| ModelShare | no name of its own: read by its project on a cluster | QueryModelBudget (the project's members), ChangeModelShares (an owner of the project, claimed in the console or in Git) |
| CapabilityUsage | no name of its own: read by its project, or by its cluster | QueryCapabilityUsage (whoever may read the project; every project of a cluster for a Cluster Admin) |
| Invitation | `organizations/{organization}/invitations/{invitation}` | Get, List, Create (staff) |
| Member | `organizations/{organization}/members/{member}` | Get, List, Create (staff), Update (staff, `role` only), Delete (staff) |
| Project | `projects/{project}` | Get, List, Update (`billing_account` staff only), Delete, Undelete, ClaimProject, ReleaseProject, QueryProjectUsage |
| ProjectMember | `projects/{project}/members/{member}` | Get, List, Create, Delete |
| Placement | `projects/{project}/placements/{placement}` | Get, List, ConfirmPlacement, MintSeedToken (broker) |
| BillingAccount | `billingAccounts/{billing_account}` | Get, List, Create (staff) |
| Subscription | `billingAccounts/{billing_account}/subscriptions/{subscription}` | Get, List, Create (staff), Update (staff) |
| Agent | `projects/{project}/placements/{placement}/agents/{agent}` | Get, List, Update (`reporting_mode` only), RevokeAgent |
| ProvisioningToken | `projects/{project}/placements/{placement}/provisioningTokens/{provisioning_token}` | Get, List, Create, CancelProvisioningToken |
| BrokerToken | `organizations/{organization}/clusters/{cluster}/brokerTokens/{broker_token}` | Get, List, Create, CancelBrokerToken |
| HubHealth | `hubHealth`, a singleton | Get (staff) |
| Site | `site`, a singleton | Get, ResetSite (reset user) |
| ResetRecord | `resetRecords/{reset_record}` | Get (staff), List (staff) |

Organizations, projects and billing accounts are top-level, as in Google
Cloud. A project names its parent organization and the billing account it is
billed to. A cluster sits under its organization, and its ID is unique
within that organization only. Methods marked staff are for Holos staff
only.

`site` is the site the console runs as: its `environment`, staging or
production as `CONSOLE_ENVIRONMENT` sets it, and its `base_domain`. It also
says whether the caller may reset the site, in `reset_allowed`, and why not,
in `reset_disabled_reason`, so the admin panel, a script and Claude draw the
same answer from the server. Only the person whose email
`CONSOLE_RESET_USER` names, signed in as themselves with a verified email,
may call `ResetSite`, and they type the environment's name to confirm it in
`confirm_environment`. A reset takes a database backup first and stops with
UNAVAILABLE when the backup fails, before anything is deleted. It leaves the
site blank, or blank with the known good test data, and returns a
`google.longrunning.Operation` whose metadata, `ResetSiteMetadata`, names
the step in progress and the backup. Each reset leaves a `ResetRecord`, the
audit entry no reset deletes.

A client follows an operation with `google.longrunning.Operations`, whose
Connect code is in `gen/google/longrunning/longrunningpbconnect`. Its
messages are Google's own package,
`cloud.google.com/go/longrunning/autogen/longrunningpb`.

A cluster is unmanaged, and waits for its broker, until a Cluster Admin enrolls a broker
on it, and managed after; the identity its broker reported for the cluster
is kept in `broker_identity`. Registering a cluster is the first step of
enrolling its broker, so only a member with the permission `clusters:enroll`,
a Cluster Admin or an owner, may call `CreateCluster`. The person who
registered a cluster, the organization's owners and staff may delete it,
and only while each of its placements is released or deleted. A deleted
cluster's ID may be registered again, and starts with no placements.

A Cluster Admin returns a managed cluster to unmanaged with
`UnmanageCluster`, naming the `broker_identity` they saw, such as after
the platform team uninstalled the broker. Its projects keep running,
unmanaged. The call cancels the cluster's broker tokens, which revokes the
broker's NATS user, and settles every placement that waited on the broker,
with reason `CLUSTER_UNMANAGED`, so no claim waits forever.

A managed cluster's `claimPolicy` is who may claim there and how many
projects: the email domains and addresses allowed, a cap per person and
for the cluster, and the hold before a released namespace is deleted. The
platform team commits it to git and the broker enforces it. The console
only shows it, as the broker last reported it. The hold is at least 1
hour. An unmanaged cluster has no claim policy: `GetClaimPolicy` is
NOT_FOUND.

A `Capability` is something a cluster offers, as its broker last reported
it. `ListCapabilities` lists them for one cluster or, with the cluster ID
`-`, for all of them. With a `project`, each says in `project_status` whether
that project can use it there. Two settings decide it. *Available* is who may
have it: `access` is open, limited to a list or withdrawn. *Enabled* is
whether a project has it now: by default, by an owner of the project, or by
the platform team. No answer holds the list of projects. When a project
cannot use one, `reasons` says why:

| Capability reason | Next step |
|---|---|
| `REASON_NO_LONGER_OFFERED` (with `show_deleted`), `REASON_WITHDRAWN`, `REASON_LIMITED`, `REASON_NOT_READY` | Ask the capability's `contact`. |
| `REASON_PROJECT_NOT_ON_CLUSTER` | Claim the project on the cluster, once the person agrees. |
| `REASON_PROJECT_NOT_MANAGED` | An owner confirms the placement in the console. |
| `REASON_PLACEMENT_NOT_READY` | Read the placement's state, reason and message. |
| `REASON_NOT_ENABLED` | An owner of the project enables it. |
| `REASON_NEEDS_KUBECTL`, `REASON_CONNECTOR_NOT_REACHABLE` | Use Claude Code. With these two alone, the capability is usable. |

`lists` and `forms` of a capability say how the console shows what a project
made with it, and how a person makes or changes one. They hold no object.

The cluster's own `holos.api.v1.Capability` has the same reasons, with the
same numbers, for what a cluster can know. It knows one cluster and has the
instructions; the console knows every cluster and has none.

`Cluster.connector` is where a cluster's capabilities are used. The console
keeps the first address the broker reports. Another one waits in
`pending_connector` until a Cluster Admin confirms it with
`ConfirmClusterConnector`, since a false address would collect sign-ins.
`Cluster.catalog_state` says why a cluster lists no capabilities: no broker,
a broker that is too old, silent or yet to report, or no Holos API. Only
`CATALOG_STATE_CURRENT` with an empty list means that it offers nothing.

A `GitProject` is a project the platform team claimed in Git on one cluster,
with its owners, editors and viewers, as the cluster's broker last reported it.
It changes in Git alone. It is never joined with a `Project` of the same ID:
the two are different projects. A member's `user_id` is set when an active member
of the organization has verified that email address. Every member of the
organization sees the owners. The editors and viewers are for the project's
owners, the organization's owners and staff, and `owners_only` says when they
are left out. `Cluster.git_projects_state` says why a cluster lists none.

A `ProjectObject` is one object that a project made on a cluster with a
capability, such as a static site: its name, and the fields that the
capability's lists and forms name. The members of the project alone read them,
and not an owner of the organization who is none of them, nor staff. The state in the answer
says why a list is empty, and `object_count` above `total_size` says that the
report was cut. `caller_role` says whether the caller may change one with a form: an
owner and an editor may, and a viewer may not. `deletion` says whether the
console offers to delete them. An object with a `holder` is never offered, since
a Git repository or another object would make it again. `SubmitObjectDeletion`
deletes one object by its name and its UID, as the person who asked, and the
capability does not have to be on.

`ClaimProject` claims a project on a list of cluster IDs, read in the
project's organization. It makes the project when it does not exist, adds
each cluster the project is not on yet, revives a released placement,
retries a refused one and starts a deleted one afresh, and never removes a
cluster. It returns the Project
at once, with a summary of each placement's state and reason in
`placements`, and the full names of the clusters the project could be
claimed on and is not in `available_clusters`. A project ID held by another
organization, by a project the caller cannot read or by a deleted project is
refused with ALREADY_EXISTS, naming no organization. The billing account may
be left out when the organization has exactly one.

A claim needs a broker to answer it, so `ClaimProject` refuses a cluster
with no enrolled broker with FAILED_PRECONDITION and the
`google.rpc.ErrorInfo` reason `CLUSTER_HAS_NO_BROKER`. Such a cluster's
`broker_connection_state` is `NO_BROKER`: no broker enrolled yet, the cluster
was returned to unmanaged, or its broker's token was cancelled. Its projects
stay, and an owner can release them. `available_clusters` leaves it out.

`ReleaseProject` releases a project from the cluster IDs it names, all or
nothing. `DeleteProject` is refused while the project has an unreleased
placement.

On a managed cluster the console hands each claim to the cluster's broker,
as the person who claims. It asks the broker to make the project's
`ProjectRoot`, and the placement is PENDING_BROKER until the broker
answers. A release asks the broker to delete the root, and the placement is
RELEASING until then. So a claim or release that asks the broker something
needs a person the broker can act for: signed in as themselves, with a
verified email. Staff acting as staff, and impersonated sessions, are
refused. When the console could not ask, the placement's `message` says
why, and the same claim or release asks again.

When a broker enrolls on a cluster, its waiting and ready placements become
WAITING_FOR_OWNER. Their agents keep working. An owner sees the cluster's
`broker_identity` and confirms the hand over with `ConfirmPlacement`, naming
that identity, or declines it by releasing the project from the cluster.

The broker then adopts the namespace of the project's name, when one
exists: a release deletes it, with everything in it, after the hold. It
adopts one only when the namespace holds the marker, the ConfigMap
`holos-project-adoption` whose key `placement` names the placement, such as
`projects/checkout/placements/dev-east`. Without it the placement is
REFUSED with `REASON_ADOPTION_PROOF_MISSING`, and an owner makes the marker
and confirms again. The claim's record says that an owner confirmed, in the
claim `holos_adopt`, so a plain claim never takes over a namespace.

A project ID and a cluster ID match `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, are 2
to 54 characters long, and do not start with `kube-` or `project-`, the
prefixes every platform reserves, so that a project ID can name its
namespace on any cluster. A name one platform reserves on its own is
refused only on that cluster's placement, with `REASON_NAME_RESERVED`.

A placement is the project on one cluster. Its ID is the cluster's ID, and
its `message` holds the broker's last words about it. It is the parent of that cluster's agents and provisioning
tokens, so the rules of one agent at a time and of one ACTIVE or BOUND token
hold per placement.

| Placement state | Meaning |
|---|---|
| `STATE_WAITING_FOR_AGENT` | A placement from before a claim needed a broker, on an unmanaged cluster, whose agent has not connected. An owner releases it, or a Cluster Admin enrolls a broker. |
| `STATE_PENDING_BROKER` | On a managed cluster, the broker has not answered the claim. |
| `STATE_WAITING_FOR_OWNER` | A broker enrolled after the placement was made; an owner confirms the hand over. |
| `STATE_READY` | The agent is connected, or the broker made the namespace. |
| `STATE_REFUSED` | The broker refused the placement; `reason` and `message` say why. |
| `STATE_RELEASING` | Released from a managed cluster, the broker has not answered. |
| `STATE_RELEASED` | Released; its agents are cut off. The placement is kept. On a managed cluster the broker cut access, and the namespace stays until `purge_time`, the end of the hold; a claim before then restores it. |
| `STATE_DELETED` | The hold ended and the broker deleted the namespace. A claim starts the placement afresh and restores nothing. |

A broker that refuses a claim names the rule in `reason`, and its own
words in `message`:

| Placement reason | Meaning |
|---|---|
| `REASON_NAME_RESERVED` | The platform reserves the project's ID on its own. |
| `REASON_POLICY_DOMAIN` | The claim policy allows neither the email's domain nor the address. |
| `REASON_POLICY_ADDRESS` | The claim policy allows no domain, and does not list the address. |
| `REASON_POLICY_CAP_PER_PERSON` | The person holds as many projects on the cluster as the policy allows. |
| `REASON_POLICY_CAP_PER_CLUSTER` | The cluster holds as many projects as the policy allows. |
| `REASON_NAMESPACE_NOT_ADOPTABLE` | A namespace of the project's name exists and may not be adopted. |
| `REASON_ADOPTION_PROOF_MISSING` | A namespace of the project's name exists, without the marker object that names the placement. |
| `REASON_ROOT_NOT_READY` | The root is made and not ready yet; the placement stays PENDING_BROKER. |
| `REASON_BROKER_REFUSED` | Any other refusal. |

Staff add a person to an organization as a member, by email and role, with
no invitation; the person signs in the first time with an email code or a
password. A member is a WorkOS organization membership, and its ID is that
membership's id in lower case with a hyphen for the underscore.
Invitations need a WorkOS plan that sends email.

Staff change a member's role, owner, member or cluster admin, with
`UpdateMember`. A cluster admin, WorkOS role `cluster-admin`, has every
permission of a member, may claim projects, and enrolls brokers on the
organization's clusters. An owner of an organization is an owner of every
project in it. A project member is a
person's grant of a role on a project: direct, made on the project, or
inherited from the organization. `ListProjectMembers` lists the effective
grants, each with its `source` and, for an inherited grant, the organization
it comes from in `inherited_from`. Create and Delete change direct grants
only, and Update changes the role of one; only an active member of the
project's organization can be given one. The roles are owner, editor and
viewer, and the highest a person holds applies. An editor and a viewer hold
their role on the project's clusters and change nothing in the console. A project member's ID is the person's WorkOS user id in lower case with
a hyphen for the underscore, and a direct and an inherited grant of the same
person share it. `Project.owners` lists the direct owners only. The project's
owners, direct or inherited, and staff manage its members.

A project here is a console project, `console.holos.run/Project`. It is
not a `holos.api.v1` project, `api.holos.run/Project`, though both are named
`projects/{project}`.

A Machine Room site enrolls as the agent of a placement, the project on one
cluster, with a provisioning token of that placement. Only the project's
owners create tokens; owners and Holos staff cancel them. A site must bind a
token within 10 minutes, and creating one cancels the placement's ACTIVE or
BOUND token. The token is a Choria provisioning JWT,
which no response holds. `CreateProvisioningToken` returns its one-time
`install_uri` instead, on the host of the project's organization. Its first
GET, within the token's 10 minutes, serves the Secret
`holos-agent-provisioning` with the JWT in `token` and the token's ID in
`token-id`, so `kubectl apply -n <namespace> -f <install_uri>` puts the
token into the site's namespace. Every later GET is 410 Gone. The site
enrolls with the token through Choria Provisioner at `enroll.holos.build`. A helper beside
Provisioner calls `MintAgentUser` in `holos.console.provisioning.v1`, and
the console checks the JWT itself and mints the site's NATS user.

The first site key binds the token, and the token becomes BOUND. A bound
token does not expire. The same key gets the same agent back, with a new
user JWT for the same key. The token is spent when the site first connects
to `uplink.holos.build`, and only then does the console revoke the
placement's previous agent. Cancelling a BOUND token revokes the agent it
minted and leaves the previous agent alone. The console keeps a token's 20
newest refusals, with their reasons, in `refusals`, and counts them all in
`refusal_count`.

| Token state | Meaning |
|---|---|
| `STATE_ACTIVE` | No site has bound the token, and it has not expired. |
| `STATE_BOUND` | A site minted its NATS user with the token but has not connected to the hub. |
| `STATE_SPENT` | The token's site first connected to the hub. |
| `STATE_CANCELLED` | The token was cancelled while ACTIVE or BOUND. |
| `STATE_EXPIRED` | The token reached `expire_time` before any site bound it. |

| Service | Method | Caller |
|---|---|---|
| `holos.console.provisioning.v1.ProvisioningService` | MintAgentUser, MintBrokerUser | The provisioning helper, with a service token, over Fly's private network |

A cluster's broker enrolls with a broker token of the cluster. Only a member
whose role grants `clusters:enroll`, a Cluster Admin or an owner, creates
one, in the web pages; no MCP tool does. Those members and Holos staff
cancel one. A broker must bind a token within 7 days, and creating one
cancels the cluster's ACTIVE or BOUND token. `CreateBrokerToken` returns
the token's one-time `install_uri`. Its first GET serves the Kubernetes
Secret `holos-broker-provisioning`, with the JWT in `token` and the
token's ID in `token-id`, so `kubectl apply -n <namespace> -f
<install_uri>` fills the Secret the broker's package makes empty, and the
token never enters git. Every later GET is 410 Gone. The field `secret`,
which held the Secret before, is deprecated.

When the broker seeds a placement's project agent, it calls
`PlacementService.MintSeedToken` over HTTPS and writes the token into the
namespace's `holos-agent-provisioning` Secret itself. The token is a
provisioning token of the placement whose `namespace` is the placement's
namespace, carried in the JWT's extension `namespace`. A site that reports
another namespace is refused with `REASON_NAMESPACE_MISMATCH`. The site
reports its namespace itself, so the binding narrows where an honest site
uses the token, not who can present it. An owner's ACTIVE or BOUND token,
or an agent that already enrolled, refuses the call.

The broker signs the request with its site key, the ed25519 NATS user key
it enrolled with, as the Go package `brokerauth` does:

| Header | Holds |
|---|---|
| `Holos-Broker-Key` | The broker's NATS user public key, `U...`. |
| `Holos-Broker-Timestamp` | The broker's clock, in whole seconds since the epoch. |
| `Holos-Broker-Signature` | The ed25519 signature, unpadded base64url, of `holos-broker-request-v1`, the method, the URL path, the timestamp and the body's SHA-256 in hex, one per line. |

The console accepts a timestamp within 60 seconds of its own clock and
each signature once. Otherwise it refuses with UNAUTHENTICATED and the
reason `BROKER_REQUEST_UNSIGNED`, `BROKER_REQUEST_BAD_SIGNATURE`,
`BROKER_REQUEST_STALE` or `BROKER_REQUEST_REPLAYED`. A key that is not the
current broker key of the placement's cluster is refused with
PERMISSION_DENIED and the reason `NOT_THE_CLUSTER_BROKER`.

The broker enrolls through Choria Provisioner, as a site does. The helper
calls `MintBrokerUser`, with the UID of the cluster's `kube-system`
namespace from the broker's fact `kube_system_uid`. The first broker to
bind records that UID in `Cluster.broker_identity`, as the broker
reported it, and the cluster becomes managed. The console cannot check the
UID. A broker that reports another UID for the cluster is refused with
`REASON_CLUSTER_IDENTITY_MISMATCH`. A broker with the same UID enrolls with
a new token, and when it first connects the console revokes the previous
broker's user. `Cluster.broker_connection_state` says whether the broker
reaches the hub. Enrolling changes no placement of the cluster. The broker
token states are those of a provisioning token.

Cancelling a BOUND or SPENT broker token revokes its broker's NATS user,
which cuts off a connected broker. If no broker ever connected on the
cluster and no other token is BOUND, the cluster becomes unmanaged again
and its `broker_identity` is cleared, so a token applied on the wrong
cluster does not pin it.

The agent in a customer's cluster sends its counts as a
`ReportUsageSnapshotRequest`, the usage snapshot, and receives a
`ReportUsageSnapshotResponse`, the directive, which tells it when to report
again and whether to report, pause or stop. Both are plain messages in
`proto/holos/console/v1/cluster_agent.proto`. This package defines no
service that carries them; Machine Room carries them over the Holos hub. The
project's owners and staff set the mode with `UpdateAgent`, which changes
`reporting_mode` and nothing else: the console never sends an agent new code
or configuration.

A Machine Room agent carries both over the Holos hub, encoded as protobuf
JSON:

| Message | Where it travels |
|---|---|
| `ReportUsageSnapshotRequest` | A Machine Room submission with the subject `holos.console.usage`. The console reads it as `machine_room.submit.{organization}.{project}.holos.console.usage` and takes the organization and project from the subject, never the payload. |
| `ReportUsageSnapshotResponse` | The key `holos.console.agents.{agent}.directive` of the project account's `CONFIG` bucket, which Machine Room copies down to the agent's site with no `ConfigBucketPrefix`. The console writes it after each snapshot it accepts, whenever the reporting mode changes, and with `REPORTING_MODE_STOP` when the agent is revoked. |

Staff read the health of the Holos hub, `holos-nats`, with
`HubService.GetHubHealth`. It says whether the hub is HEALTHY, DEGRADED or
DOWN, with a finding for each check that failed, and shows each server,
the meta group's leader, each stream and its replicas, the console's
consumer of each project's stream, the agents connected in each project,
the newest refusals of mints and two probes of `holos-provision`. The
server reads it from the hub's system account and keeps it 15 seconds.

## The delegation record

Nothing else that travels from the console to a cluster says who asked. The
delegation record does: who the person is, which cluster and project, which
single object the request is for, and for how long it may be believed. It
is a JWT that the console signs with a key of its own, named by `kid` in the
header and served by its OIDC discovery. The cluster's holos-authenticator
and broker verify it. `proto/holos/console/delegation/v1/delegation.proto`
documents it, and the Go package `github.com/holos-run/api/delegation`,
which has no Kubernetes dependency, signs it (`Sign`), verifies it
(`Verify`) and checks its shape (`Claims.Validate`), so the console and the
cluster side compute the same bytes. Its algorithms are EdDSA, ES256/384/512,
RS256/384/512 and PS256/384/512; `none` and HMAC are refused.

| Claim | Type | Holds |
|---|---|---|
| `iss` | string | The console's issuer URL, matched byte for byte. |
| `aud` | string | The cluster identifier the console issues and the platform team sets in site values. Not the `kube-system` UID. One string, never a list. |
| `sub` | string | The person's WorkOS user id: who asked, claimed or released. Empty only in an owner change that names no person. |
| `email` | string | The person's email address, in lower case. Empty only in an owner change that names no person. |
| `email_verified` | boolean | True, in every record of a person, claims and releases included; false only in an owner change that names no person. |
| `groups` | strings | Exactly one: `/projects/{project}/roles/owner`, or `/projects/{project}/roles/editor` in a form write or an object delete of an editor, or `/projects/claimers` for a first write. None for an owner change, a claim or a release. |
| `holos_purpose` | string | `contract-write`, `first-write`, `owner-change`, `contract-delete`, `claim`, `release`, `form-write` or `object-delete`. |
| `holos_project` | string | The project's ID, the object's namespace. |
| `holos_placement` | string | The placement's ID, the cluster's ID. |
| `holos_api_group` | string | The object's API group, without its version. |
| `holos_kind` | string | The object's kind. In a form write and an object delete, the plural name of the kind, which is what a form and a list name. |
| `holos_name` | string | The object's name. |
| `holos_request_id` | string | A lowercase UUID4 the console picks for the request. |
| `jti` | string | The request ID again. |
| `iat`, `exp` | number | Seconds since the epoch, exactly 10 minutes apart. |
| `holos_owners` | strings | Owner change only: every owner's email, lower case, sorted, no repeats. |
| `holos_owners_generation` | number | Owner change only: a counter of 1 or more that only grows with each change of the owners, editors, viewers, name, description, enabled capabilities, host approvals, limits, stops, lifts of stops, model shares, path approvals or access approvals. |
| `holos_editors`, `holos_viewers` | strings | Owner change only: every editor's and every viewer's email, in the form of `holos_owners`, each address in one list alone. Absent when empty. |
| `holos_display_name`, `holos_description` | string | Owner change only: the project's name, up to 63 characters on one line, and what it is for, up to 500. Absent when empty, and for a broker whose `ClaimPolicy.project_details` is false. |
| `holos_enabled_capabilities` | strings | Owner change only: the ID of each capability that an owner of the project enabled on the cluster, sorted, no repeats, at most 200. Absent when empty, and for a broker whose `ClaimPolicy.project_capabilities` is false. |
| `holos_host_approvals` | objects | Owner change only: each host outside the cluster that an owner of the project approved on the cluster, for one app or agent: its `kind`, `name` and `host`, and the `approver`, a WorkOS user id. Sorted by `{kind}/{name}/{host}`, no repeats, at most 100 and 16 KiB in that form. Absent when empty, and for a broker whose `ClaimPolicy.host_approvals` is false. |
| `holos_limits` | objects | Owner change only: each limit that an owner of the project raised on the cluster: its `figure`, the name in the ResourceQuota, its `value`, such as `16Gi`, and the `raiser`, a WorkOS user id. Sorted by figure, no repeats, at most 32. The cluster never holds one above the maximum that the platform team sets in Git. Absent when empty, and for a broker whose `ClaimPolicy.project_limits` is false. |
| `holos_stops` | objects | Owner change only: what an owner of the project or the platform team stopped on the cluster: the `kind` and `name` of the object, or `Project` and the project's ID for everything in it, the `authority`, `owner` or `platform-team`, the `reason`, up to 200 characters on one line, and who and when: the `person`, a WorkOS user id, their `email`, and the `time`, in seconds since the epoch. Sorted by `{kind}/{name}/{authority}`, no repeats, at most 50 of apps for each authority. It is not the whole list: a stop that the cluster holds stays until a lift of it. Absent when empty, and for a broker whose `ClaimPolicy.stoppable_kinds` is empty. |
| `holos_stop_lifts` | objects | Owner change only: the stops that somebody lifted: the `kind`, `name` and `authority` of the stop, the `lifter_authority`, by what right the person lifts it, and their `person`, `email` and `time`. The broker refuses an owner's lift of a stop of the platform team. In the order of `holos_stops`, at most 102, and none in both. |
| `holos_model_shares` | objects | Owner change only: each share of the project's model budget that an owner of the project set on the cluster, for one app or agent: its `kind` and `name`, its `amount` in US dollars for a day, such as `2.50`, and the `setter`, a WorkOS user id. Sorted by `{kind}/{name}`, no repeats, at most 50. The budget that the platform team sets in Git always holds too, so the shares may add up to more. Absent when empty, and for a broker whose `ClaimPolicy.model_share_kinds` is empty. |
| `holos_path_approvals` | objects | Owner change only: each path of an app that an owner of the project opened to programs on the cluster: the `kind` and `name` of the app, the `path`, the `way` that callers prove themselves by, `github`, `standard-webhooks`, `token` or `cluster-token`, the `secret` and `key` of a signature or the `issuer` and `subjects` of a token, and the `approver`, a WorkOS user id. Sorted by the text that a cluster keeps (`PathApproval.String`), no repeats, at most 100. What the platform team denies in Git always wins. Absent when empty, and for a broker whose `ClaimPolicy.path_approvals` is false. |
| `holos_access_approvals` | objects | Owner change only: each opening of the project that an owner of it approved on the cluster. For an app of another project: its `project` and `service_account`, the `service` that it may call, the `methods` and `paths`, each absent for every one, and the `time` of the approval, in seconds since the epoch. For a block of addresses at the project's names: `addresses`, such as `203.0.113.0/24`. Each has the `approver`, a WorkOS user id. Sorted by the text that a cluster keeps (`AccessApproval.String`), no repeats, at most 100. What the platform team denies in Git always wins, and the cluster does not let in a project that took its name after the `time`. Absent when empty, and for a broker whose `ClaimPolicy.access_approvals` is false. |
| `holos_placement_generation` | number | Claim and release only: a counter of 1 or more that only grows, shared by the claims and releases of one placement. |
| `holos_adopt` | boolean | Claim only: `true` when an owner confirmed the hand over of a placement, so the broker may adopt the project's namespace. Absent otherwise. |

The object and the purpose are top-level string claims, so the
authenticator can map each to an `Impersonate-Extra-` header and an
admission policy can match the namespace, kind and name against them. Each
purpose has one shape, and `Validate` refuses any other: one group, the
project's owner group for a contract write or delete and the claimers group
for a first write, and the whole object; or, for a form write or an object delete, the owner or the
editor group by the person's role, and the whole object; or, for an owner change, no group,
no object but the project and placement, and the lists of owners, editors
and viewers with their one counter; or, for a claim or a release, no group, no object but the project
and placement, the person, and the placement counter. Only an owner change
may name no person. The record holds no digest of the instance: it is
bound to one object, not to its content. The console signs a fresh record
about every 3 minutes while a request stands.

`Verify` takes the purposes the verifier accepts at that point, and refuses
a record of any other with `REASON_PURPOSE_MISMATCH`: the broker accepts
contract write, first write and contract delete at an object's key, owner
change alone at the owners key, and claim and release at the placements
key; the authenticator's backend for writes accepts contract write and
contract delete, and its first-write backend first write alone. It also
refuses a payload with a claim it does not know, a claim spelled in
another case or a claim given twice.

Every record is a bearer token at the authenticator for its whole
lifetime, whatever its purpose. So the authenticator's backend and the
cluster's admission must enforce `holos_purpose` against the verb: no
backend accepts an owner change, a claim or a release, a delete is
allowed only with contract delete or object delete, and a create or update
only with contract write, first write or form write.

The console writes an `Envelope`, the record with the contract instance as a
`google.protobuf.Struct`, as protobuf JSON to the broker's `CONFIG` bucket,
which Machine Room copies down to the site:

| Key | Holds |
|---|---|
| `holos.console.delegations.{project}.{api_group}.{kind}.{name}` | The record for one object, with every `.` of the API group and the name written as `_`. A contract delete replaces the write's envelope, so the bucket's replay does not apply the instance again. |
| `holos.console.owners.{project}` | The project's newest owner change, with no instance. It lists at least one owner. The console lists the editors and viewers only for a broker whose `ClaimPolicy.project_roles` names the roles, since an older one refuses a claim it does not know; when a broker starts to name them, the counter grows. The broker applies it with `CheckOwnerChange`: a higher counter than the one it holds applies, the same change again does nothing, and anything else is `REASON_COUNTER_STALE`. |
| `holos.console.placements.{project}` | A `holos.console.v1.PlacementRecord`, not an `Envelope`: the project's `ClaimRecord`, with the first-write record of its root, or its `ReleaseRecord`. A release replaces the claim, and a claim again the release. The broker applies it with `CheckPlacementChange`, and checks a claim's first write, and that it is for the root's kind, with `CheckClaim`. It keeps the counter in its own state, not on the root alone, and for at least `Tombstone`, 11 minutes, after it deletes the root. A missing key is never read as a release. |
| `holos.console.forms.{project}.{digest}` | A `holos.console.v1.FormChangeRecord`, not an `Envelope`: what a person filled in in a form of a capability. `FormChangeKey` makes the digest from the object, the form and, for one entry of a list, the entry. The console signs it once, so a change that the cluster did not make in 10 minutes is not made later, and sends it only to a broker whose `ClaimPolicy.form_changes` is true. |
| `holos.console.broker.update` | A `holos.console.v1.EmergencyUpdateDirective`: an `EmergencyUpdate`, an image digest, the versions it replaces and an expiry, in signed bytes, with a Sigstore bundle whose DSSE envelope has the payloadType `application/vnd.holos.broker-emergency-update+protobuf`, by the offline Holos release key. The broker verifies it with no network call. The expiry stops new uses only: a broker on the image leaves it when git pins a version not in the list. |
| `holos.console.broker.renewal` | A `holos.console.v1.IdentityRenewalDirective`: a renewal token for the broker's own identity. An agent's is at `holos.console.agents.{agent}.renewal` of its placement's bucket. |

A write, a first write and a delete of an object share its key, so the
broker tells them apart by the instance: an envelope with one is a write or
a first write, and one without is a delete. `CheckEnvelope` refuses a
delete that carries an instance, and a write that carries none, as a
purpose mismatch, and checks that a write's instance is the record's
object. The whole bucket, every envelope and directive in it, holds at most
1 MiB.

The broker sends an `Answer` back as a Machine Room submission with the
subject `holos.console.delegation.answer`: the request ID, a state,
APPLIED, REFUSED or FAILED, a `Reason` and a message for the person, so a
refusal reaches them. The console takes the cluster from the subject, never
the payload. The answer to an owner change says which host approvals,
raised limits, model shares, path approvals and access approvals the cluster holds, and which it does not, each with its reason,
and a limit that is too high with the maximum. It has every stop that the
cluster holds of the project, and each stop or lift that it did not take.

The broker also sends, as Machine Room submissions, a
`holos.console.v1.PlacementReport` with the subject
`holos.console.broker.placement`, the state a claim or a release reached
with its reason and message, and its `ClaimPolicy` with the subject
`holos.console.broker.claimpolicy`. A claim asks for no project agent: the
broker seeds one for every claim.

What the cluster offers goes as a set of `holos.console.v1.CapabilityReport`
with the subject `holos.console.broker.capabilities`, one message for each
capability, with the set's number and size. The console swaps a set whole. No
report holds a condition's message or the instructions.

The projects claimed in Git go as one `holos.console.v1.GitProjectsReport` with
the subject `holos.console.broker.gitprojects`. A platform team that withholds
them has the broker send a report that says so and holds no project.

What each project made goes as one `holos.console.v1.ProjectObjectsReport` for
each project, with the subject `holos.console.broker.objects`. It has the fields
that a capability's lists and forms name, and no other. It also has the
project's limits: what the project uses, the limit, the default and the maximum. From
v0.61.0 it has the project's model budget too, and never what was spent of it.

How many objects the projects had goes as `holos.console.v1.CapabilityUsageReport`,
with the subject `holos.console.broker.usage`, for each of the last seven days in
UTC. It has the highest count of the day for each kind that a capability offers,
and says which kinds the broker could not count.

## Layout

- `proto/holos/api/v1/`, `proto/holos/console/v1/` and
  `proto/holos/console/provisioning/v1/` hold the `.proto` files.
- `gen/holos/api/v1/` holds the generated Go messages of `holos.api.v1`,
  package `apiv1`, and `gen/holos/api/v1/apiv1connect/` its Connect clients
  and handlers.
- `gen/holos/console/v1/` holds the generated Go messages of
  `holos.console.v1`, package `consolev1`, and
  `gen/holos/console/v1/consolev1connect/` its Connect clients and
  handlers.
- `gen/holos/console/provisioning/v1/` holds the generated Go messages of
  `holos.console.provisioning.v1`, package `provisioningv1`, and
  `gen/holos/console/provisioning/v1/provisioningv1connect/` its Connect
  client and handler.
- `proto/holos/console/delegation/v1/` holds the `.proto` file of
  `holos.console.delegation.v1`, and `gen/holos/console/delegation/v1/`
  its generated Go messages, package `delegationv1`. It has no service.
- `delegation/` holds the Go package `github.com/holos-run/api/delegation`,
  which signs, verifies and checks a delegation record. It depends on
  `github.com/go-jose/go-jose/v4` and on no Kubernetes package.
- `brokerauth/` holds the Go package `github.com/holos-run/api/brokerauth`,
  which signs and verifies a broker's request to the console. It depends
  on `github.com/nats-io/nkeys`.
- `brokerupdate/` holds the Go package
  `github.com/holos-run/api/brokerupdate`, which signs and verifies the
  emergency update of a broker. It uses the standard library's ed25519.

- `stops/` holds the Go module `github.com/holos-run/api/stops`, which reads the
  stops of a cluster's projects from the Kubernetes API, and says whether an app
  is stopped and by whom. It is a module of its own, tagged `stops/v*`, so that no
  other package here depends on Kubernetes.

The generated code is checked in, so a consumer needs only:

```bash
go get github.com/holos-run/api
```

## Regenerate

Install the tools once, then generate, lint, build and test:

```bash
make tools
make generate
make lint
make test
```

`make lint` runs `buf lint` and Google's `api-linter`. `make breaking`
compares the protos with `main`. CI runs all of these on every pull request
and fails if `gen/` is not up to date.

## Changes

### v0.61.0

An owner of a project splits its model budget in the console, and a cluster reports the
budget that the platform team set. Every change is additive:

- In `holos.console.v1`: `ModelBudgetService`, with `QueryModelBudget` and
  `ChangeModelShares`, for a project claimed in the console or in Git; and
  `ProjectObjectsReport.model_budget`, with the budget for a day and the URL of the page
  that shows what the project spent.
- In the Go package `catalog`: `CheckReportedModelBudget`.

### v0.60.0

An owner of a project lets in an app of another project, or a block of addresses, and the
cluster turns the approval into a policy of the mesh. Every change is additive:

- In `holos.console.delegation.v1`: `Claims.access_approvals`, `AccessApproval`,
  `Answer.access_approvals` and `Answer.refused_access_approvals`. The console sends the
  claim only to a broker whose `ClaimPolicy.access_approvals` is true.
- In `holos.console.v1`: `AccessRequestService`, with which the people of a project ask to
  call a service of another one, or for a block of addresses, and the owners of the project
  that is opened answer, and `ClaimPolicy.access_approvals`.

### v0.59.0

An owner of a project opens a path of an app to programs, such as a webhook of GitHub,
and the cluster holds the approval. Every change is additive:

- In `holos.console.delegation.v1`: `Claims.path_approvals`, `PathApproval`,
  `Answer.path_approvals` and `Answer.refused_path_approvals`. The console sends the
  claim only to a broker whose `ClaimPolicy.path_approvals` is true.
- In `holos.console.v1`: `PathRequestService`, with which the people of a project ask for
  a path and its owners answer, and `ClaimPolicy.path_approvals`.

### v0.58.0

An owner of a project splits the project's model budget among its apps and agents, and
the cluster holds the shares. Every change is additive:

- In `holos.console.delegation.v1`: `Claims.model_shares`, `ModelShare`,
  `Answer.model_shares` and `Answer.refused_model_shares`. The console sends the claim
  only to a broker whose `ClaimPolicy.model_share_kinds` is not empty.
- In `holos.console.v1`: `ClaimPolicy.model_share_kinds`.

### v0.57.0

An owner of a project or the platform team stops an app or an agent of the
project, or everything in it, and the cluster holds the stop. Every change is
additive:

- In `holos.console.delegation.v1`: `Claims.stops` and `Claims.stop_lifts`, with
  `Stop`, `StopLift` and `StopAuthority`; and `Answer.stops`, `stops_known` and
  `refused_stops`. The console sends the claims only to a broker whose
  `ClaimPolicy.stoppable_kinds` is not empty.
- In `holos.console.v1`: `ClaimPolicy.stoppable_kinds`.
- The Go module `github.com/holos-run/api/stops`, in `stops/`, with versions of
  its own: it reads the stops that a cluster holds, from the console and from the
  platform's Git repository.

### v0.54.0

The people of a project ask for a host outside a cluster, and an owner of the
project answers. The change is additive:

- In `holos.console.v1`: `HostRequestService`, with `HostRequest`. An approval
  travels to the cluster as `Claims.host_approvals`, which v0.52.0 added.

### v0.53.0

An owner of a project raises a limit of the project on a cluster, up to the
maximum that the platform team sets in Git. Every change is additive:

- In `holos.console.v1`: `ProjectLimitService`, with `QueryProjectLimits` and
  `ChangeProjectLimits`; `ClaimPolicy.project_limits`; and
  `ProjectObjectsReport.limits`.
- In `holos.console.delegation.v1`: `Claims.limits`, `LimitRaise`,
  `Answer.limits` and `Answer.refused_limits`. The console sends the claim only
  to a broker whose `ClaimPolicy.project_limits` is set.

### v0.51.0

One set of methods serves the objects of every capability of a cluster, so a
client without a shell can use one that its platform team wrote. Every change is
additive:

- In `holos.api.v1`: `CapabilityObjectService`, with `ObjectType` and
  `CapabilityObject`.
- `Capability.object_types`. A capability that has them reads as
  `USE_METHOD_CONNECTOR`, and no longer has `REASON_NEEDS_KUBECTL`.
- The comments of `CreatePostgresInstance`, `CreateValkeyInstance` and
  `CreateBucket` name the capability that takes the place of each.

### v0.50.0

A person reads how many objects each project had, by day, as the brokers
reported it. Every change is additive:

- In `holos.console.v1`: `CapabilityUsageService.QueryCapabilityUsage`, with
  `CapabilityUsage` and its `DayCount`.

### v0.49.0

A broker reports how many objects each project had of the kinds that the
cluster's capabilities offer, for each day. Every change is additive:

- In `holos.console.v1`: `CapabilityUsageReport`, which a broker sends.
- In the Go package `delegation`: `CapabilityUsageSubject`.
- In the Go package `catalog`: `CheckUsageReport`, `CheckKind`, and the limits of a
  report.

### v0.47.0

A person changes what a project made on a cluster with a form of a capability,
and the cluster makes the change as that person. Every change is additive:

- `ProjectObjectService.SubmitFormChange` and `QueryFormChange`, with `FormChange`
  and `FormChangeStatus`. A change is the values of a form, or one entry to add to
  a list or to remove from it.
- The purpose `form-write` of a delegation record, whose one group is the
  project's owner or editor group and whose `holos_kind` is a plural name, and
  `FormChangeRecord`, which carries it.
- `ClaimPolicy.form_changes`, set by a broker that makes such changes, and six
  reasons of an `Answer`.
- In the Go package `delegation`: `PurposeFormWrite`, `FormChangeKey` and
  `ObjectRef.ValidateFormObject`.
- In the Go package `catalog`: `CheckFormChange` and `NormalEmail`.

### v0.46.0

A broker reports what each project made with the cluster's capabilities, and
the project's members read it. Every change is additive:

- In `holos.console.v1`, `project_object.proto`, with `ProjectObject` and
  `ProjectObjectService`, and `ProjectObjectsReport`, which a broker sends.
- In the Go package `delegation`: `ProjectObjectsSubject`.
- In the Go package `catalog`: `NamedPaths`, the fields that a broker may
  report of an object, `CheckReportedList`, and the limits of a report.

### v0.45.0

A capability's definition says how the console shows and changes what a project
made with it.

- `Capability.lists` and `Capability.forms`, with the messages
  `Capability.ObjectList` and `Capability.Form`. A column, or an input, names one
  field of the object by its path.
- The same two fields in `CapabilityReport.ReportedCapability`, which a broker
  sends, and in `CapabilityDraft`.
- The Go package `catalog`, with the rules of a list and of a form, for a
  broker and a console.

### v0.44.0

An owner of a project enables a capability that is available to the project and
off by default. Every change is additive:

- `CapabilityService.EnableCapability` and `DisableCapability`, and
  `owner_choice` and `owner_choice_reason` of `Capability.ProjectStatus`.
- The claim `holos_enabled_capabilities` of an owner change, absent when empty,
  under its one counter. A broker built from an earlier version refuses a
  record that carries it.
- `ClaimPolicy.project_capabilities`, set by a broker that keeps the list on the
  project's namespace, as the annotation `holos.run/enabled-capabilities`. The
  console sends the list to such a broker alone.
- `Answer.enabled_capabilities`, the list the broker holds.
- A project claimed in Git can be named in `ListCapabilitiesRequest.project`
  too, and the counts and lists of a capability's projects hold the ones that the
  broker reports.
- In the Go package `delegation`: `Claims.EnabledCapabilities`,
  `ValidCapabilityID`, `ValidEnabledCapabilities` and
  `MaxEnabledCapabilities`.

### v0.43.0

The console shows the projects a platform team claims in Git, with their
members. Every change is additive:

- In `holos.console.v1`, `git_project.proto`, with the read-only resource
  `GitProject` and `GitProjectService`, and `GitProjectsReport`, which a broker
  sends.
- `Cluster.git_projects_state` and `git_projects_receive_time`.
- In the Go package `delegation`: `GitProjectsSubject`.

### v0.42.0

A platform team defines a capability in the console before it commits the
file to Git. The change is additive:

- In `holos.console.v1`, `capability_draft.proto`, with the resource
  `CapabilityDraft` and `CapabilityDraftService`, for the Cluster Admins and
  the owners of an organization alone.

### v0.38.0

The capability catalog: what each cluster offers, and whether a project can
use it. Every change is additive:

- In `holos.console.v1`, `capability.proto`, with the read-only resource
  `Capability` and `CapabilityService`, and `CapabilityReport`, which a broker
  sends.
- `Cluster.connector`, `pending_connector`, `catalog_state` and
  `catalog_receive_time`, `ClusterConnector`, and
  `ClusterService.ConfirmClusterConnector`.
- In `holos.api.v1`, `capability.proto`, with the read-only resource
  `Capability` of a project, and its `CapabilityService`.
- In the Go package `delegation`: `CapabilitiesSubject`.

### v0.37.0

A project's name and description reach its namespace. Every change is
additive:

- The claims `holos_display_name` and `holos_description` of an owner
  change, absent when empty, under its one counter. A broker built from an
  earlier version refuses a record that carries one.
- `ClaimPolicy.project_details`, set by a broker that keeps both on the
  project's namespace, as the annotations `holos.run/display-name` and
  `holos.run/description`. The console sends them to such a broker alone.
- `description` of `holos.api.v1.Project`, which the Holos API reads from the
  annotation.
- In the Go package `delegation`: `Claims.DisplayName`, `Claims.Description`,
  `ValidDisplayName` and `ValidDescription`.

### v0.36.0

A project keeps the name a person gives it, and says what it is for. Every
change is additive:

- `Project.description`, up to 500 characters of plain text.
- `ClaimProjectRequest.display_name` and `description`, of a new project. A claim
  could not carry a name since v0.21.0 removed `CreateProject`.
- An owner of a project, direct or inherited, may change its
  `display_name` and `description` with `UpdateProject`. Only Holos staff
  could call it before, and `billing_account` is still theirs alone.

### v0.35.0

Editors and viewers of a project. The protos change additively; one Go
function changes. This adds:

- `PROJECT_ROLE_EDITOR` and `PROJECT_ROLE_VIEWER`, and
  `ProjectMemberService.UpdateProjectMember`, which changes the role of a
  direct grant. `CreateProjectMember` takes all three roles.
- The claims `holos_editors` and `holos_viewers` of an owner change, absent
  when empty, and `ROLE_EDITOR` and `ROLE_VIEWER`. Writes still take the
  owner group alone.
- `ClaimPolicy.project_roles`, the roles a cluster's broker gives. The
  console lists editors and viewers only for a broker that names them.
- `pending_members` of `Placement` and `PlacementReport`: the people who
  have no account in the cluster's sign-in service yet.
- In the Go package `delegation`: `RoleEditor`, `RoleViewer`, `Members`,
  `SortMembers` and `Claims.Members`. `CheckOwnerChange` takes the
  `Members` the broker holds in place of its owners. `ParseProjectGroup`
  parses the group of every role, so a caller that wants an owner must
  check the role.

### v0.34.0

A static site is published by an upload, so that its files never pass through
a model. This is a breaking change of `holos.api.v1`, whose static sites run on
one test cluster:

- `StaticSiteService.CreateStaticSite` and `UpdateStaticSite` are removed, with
  their requests, which took a page. `StartStaticSiteUpload` replaces both.
- `StaticSiteUploadService.UploadStaticSite` is added. It takes files with
  their paths, at the URL that `StartStaticSiteUpload` returns.
- `StaticSite.PublishedPage.file_count` is added, and `digest` and
  `size_bytes` now cover every file. They are the same for a site of one page.

### v0.33.0

A site renews its own identity before it expires. Every change is additive.
This adds:

- `identity_renewal.proto` to `holos.console.v1`, with `IdentityRenewal`,
  how a renewal goes, and `IdentityRenewalDirective`, the renewal token in a
  site's bucket.
- `Agent.identity_expire_time`, `Agent.identity_renewal` and
  `Cluster.broker_identity_renewal`.
- `ProvisioningToken.renew_agent`, with which an owner renews an agent that
  expired while it was off.
- In the Go package `delegation`: `AgentRenewalKey` and `BrokerRenewalKey`.

`MintAgentUser` and `MintBrokerUser` accept a renewal JWT, and a site's
identity lasts 90 days, not a year.

### v0.32.0

`Cluster.broker_identity_expire_time`: when the identity of a cluster's
broker expires, as the broker reports it. The change is additive.

### v0.31.0

The emergency update of a cluster's broker. Every change is additive. This
adds:

- In `holos.console.v1`, `BrokerEmergencyUpdate`, and
  `Cluster.broker_emergency_update`: the update staff delivered to the
  cluster's broker, its image digest and expiry, and what the broker did
  with it.
- The Go package `brokerupdate`: `Sign`, `Verify`, `Read`, `Check`,
  `Expired`, `KeyID` and `ParsePublicKey`.

The broker patches its own StatefulSet, not a Deployment, and reports a
directive as declined where the platform opted out. The comments now say so.

### v0.30.0

Static sites. Every change is additive. This adds `static_site.proto` to
`holos.api.v1`, with the resource `StaticSite` and `StaticSiteService`:
`GetStaticSite`, `ListStaticSites`, `CreateStaticSite`, `UpdateStaticSite`,
`DeleteStaticSite`, `AddStaticSiteViewer` and `RemoveStaticSiteViewer`.

### v0.29.0

The adoption of a namespace a person made, when a placement is handed to a
cluster's broker. Every change is additive. This adds:

- In `holos.console.delegation.v1`, `Claims.adopt`, the JWT claim
  `holos_adopt`, on a claim alone. A broker built from an earlier version
  refuses a claim that carries it, with `REASON_INVALID_RECORD`.
- In the Go package `delegation`: `Claims.Adopt`, `ClaimAdopt`,
  `AdoptionConfigMap`, `AdoptionPlacementKey`, `AdoptionPlacement` and
  `AdoptionCommand`.
- `ConfirmPlacement` may confirm a REFUSED placement that an owner
  confirmed before.

### v0.27.0

The contract between the console and a cluster's platform broker. Every
change is additive. This adds:

- In `holos.console.v1`, `broker.proto`, with plain messages and no
  service: `PlacementRecord`, `ClaimRecord` and `ReleaseRecord`, which the
  console writes to a broker's bucket; `PlacementReport`, which a broker
  sends back; and `EmergencyUpdate` and `EmergencyUpdateDirective`.
- `Placement.State` `STATE_DELETED`, `Placement.purge_time`, and the
  `Placement.Reason` values `POLICY_DOMAIN`, `POLICY_ADDRESS`,
  `POLICY_CAP_PER_PERSON`, `POLICY_CAP_PER_CLUSTER`,
  `NAMESPACE_NOT_ADOPTABLE`, `ADOPTION_PROOF_MISSING`, `ROOT_NOT_READY`
  and `CLUSTER_UNMANAGED`.
- `PlacementService.MintSeedToken`, `ProvisioningToken.namespace` and
  `ProvisioningRefusal.Reason` `REASON_NAMESPACE_MISMATCH`.
- `BrokerToken.install_uri` and `install_fetch_time`; `BrokerToken.secret`
  is deprecated.
- `ClusterService.UnmanageCluster`, and `ClusterService.GetClaimPolicy`
  with the resource `ClaimPolicy`.
- In `holos.console.delegation.v1`, the purposes `PURPOSE_CLAIM` and
  `PURPOSE_RELEASE`, `Claims.placement_generation` and
  `Answer.placement_generation`.
- In the Go package `delegation`: `PurposeClaim`, `PurposeRelease`,
  `ClaimPlacementGeneration`, `Claims.PlacementGeneration`,
  `CheckPlacementChange`, `CheckClaim`, `PlacementKey`, `MinHold`,
  `Tombstone`, `PlacementReportSubject`, `ClaimPolicySubject` and
  `EmergencyUpdateKey`.
- The Go package `brokerauth`, which signs and verifies the request of
  `MintSeedToken`. The module requires `github.com/nats-io/nkeys`
  v0.4.16.

### v0.22.0

A request from the console to a cluster can say who asked. This adds:

- The package `holos.console.delegation.v1`, in `delegation.proto`, with
  plain messages and no service: `Claims`, which documents each claim of
  the delegation record, a JWT; `ObjectRef`, the single object a record is
  for; `Envelope`, a record with its contract instance in the broker's
  `CONFIG` bucket; `Answer`, with its `State` and `Reason`, which the
  broker sends back; and the enums `Purpose`, contract write, first write,
  owner change and contract delete, and `Role`, owner, editor and viewer.
- The Go package `github.com/holos-run/api/delegation`: `Sign`, `Verify`,
  `Claims.Validate`, `CheckEnvelope`, the claim names, `Lifetime` (10 minutes),
  `ResignPeriod` (3 minutes), `OwnerGroup`, `ClaimersGroup`
  (`/projects/claimers`), `EnvelopeKey`, `OwnersKey`, `AnswerSubject`
  (`holos.console.delegation.answer`), `Claims.MatchesInstance` and
  `Reason`, which maps its errors to an `Answer.Reason`.
- The module requires `github.com/go-jose/go-jose/v4` v4.1.9, and
  `make test` runs `go test ./...`.

Nothing existing changed.

### v0.21.0

The contract that `ClaimProject` and the organization's MCP connector
replaced is removed, now that the console no longer calls it. This removes:

- `ProjectService.CreateProject` and `CreateProjectRequest`. Use
  `ClaimProject`. The project ID rule now lives on
  `ClaimProjectRequest.name`.
- `Project.mcp_uri` (6). `Organization.mcp_uri` is the connector of every
  project of the organization.
- `Project.active_agent_count` (11). An agent belongs to a placement:
  `ListAgents` on `projects/{project}/placements/-` lists them.
- The project-level names of agents and provisioning tokens,
  `projects/{project}/agents/{agent}` and
  `projects/{project}/provisioningTokens/{provisioning_token}`, and their
  HTTP bindings. Only the names under a placement stay. The parent of
  `ListAgents`, `ListProvisioningTokens` and `CreateProvisioningToken` is
  a placement, or `-` for every placement in a list.

The numbers and names of the removed fields are reserved.
`DeleteProjectRequest.force` is deprecated and has no effect: a delete
needs every placement released, and a release revokes the placement's
agents. Nothing else changed but comments.

### v0.20.0

A project can be claimed on clusters. No message, field or method is
removed: `CreateProject`, `Project.mcp_uri` and `Project.active_agent_count`
stay for the clients that use them. This adds:

- `ClusterService` and the `Cluster` resource,
  `organizations/{organization}/clusters/{cluster}`, in `cluster.proto`:
  Get, List, Create and Delete. `state` is UNMANAGED or MANAGED,
  `broker_identity` is empty until a broker enrolls, and `creator` and
  `creator_email` say who registered it.
- `PlacementService` and the `Placement` resource,
  `projects/{project}/placements/{placement}`, in `placement.proto`: Get
  and List. A placement is output only, its ID is the cluster's ID, and it
  carries the cluster's full name, a `State`, a `Reason` and its times.
- `ProjectService.ClaimProject`, `POST /v1/{name=projects/*}:claim`, with
  `parent`, an optional `billing_account` and `cluster_ids`, and
  `ProjectService.ReleaseProject`, `POST /v1/{name=projects/*}:release`,
  with `cluster_ids`. Both return the `Project`.
- `Project.placements` (12), a `PlacementSummary` of each placement that is
  not released, and `Project.available_clusters` (13), both output only.
- A second pattern on `Agent`,
  `projects/{project}/placements/{placement}/agents/{agent}`, and on
  `ProvisioningToken`,
  `projects/{project}/placements/{placement}/provisioningTokens/{provisioning_token}`,
  with an HTTP binding for each method under a placement.
- `Role.ROLE_CLUSTER_ADMIN` (3), the WorkOS role `cluster-admin`.
- `Organization.mcp_uri` (7), output only: the organization's MCP
  connector, such as `https://my-organization.holos.build/mcp`.
- `cluster`, the full name of the cluster of the agent's placement, on
  `MintAgentUserResponse` (6) in `holos.console.provisioning.v1`, on
  `HubHealth.ProjectConnections` (5) and on `ReportUsageSnapshotRequest`
  (11). The usage subject of a placement's agent gains the cluster's ID:
  `machine_room.submit.{organization}.{project}.{cluster}.holos.console.usage`.

It also changes what the server accepts:

- `CreateProject` is deprecated. Use `ClaimProject`.
- A new project ID, like a cluster ID, must match
  `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, be 2 to 54 characters long, and not
  start with `kube-` or `project-`. It was 1 to 63 characters. A project
  made before the rule that breaks it cannot be claimed on a cluster: the
  claim is refused with INVALID_ARGUMENT, naming the part that fails.
- `DeleteProject` is refused with FAILED_PRECONDITION while the project
  has a placement that is not released.
- `CreateProvisioningToken` on a project that has a placement is refused
  with FAILED_PRECONDITION: name the placement.

### v0.19.0

A provisioning token reaches the site's namespace without passing
through the person or the client who issued it. This adds
`ProvisioningToken.install_uri` (17), output only and set only in the
response of `CreateProvisioningToken`: a one-time URI on the host of the
project's organization. Its first GET, before `expire_time`, serves a
Kubernetes `v1` Secret named `holos-agent-provisioning`, of type `Opaque`,
with no namespace, whose `stringData` holds `token`, the provisioning JWT,
and `token-id`, the token's ID. Every later GET, and any GET once the token
expired, was cancelled or was bound, is 410 Gone with one line that says to
issue a new token.

`ProvisioningToken.install_fetch_time` (18), output only, says when the
install URI was fetched. A token fetched but never bound means the apply or
the site's enrollment failed.

`CreateProvisioningToken` no longer returns the JWT. An old client that
reads `ProvisioningToken.token` (4) from its response gets an empty string:
the field is deprecated and never set. Such a client must read
`install_uri` instead. Nothing else changed but comments.

### v0.18.0

Holos staff can see on one page whether the hub is healthy. This adds
`HubService` and its one method, `GetHubHealth`, in `hub.proto`, which
reads the singleton `HubHealth`, `hubHealth`. Only Holos staff may call
it. Every field is output only:

- `state`, HEALTHY, DEGRADED or DOWN, and `findings`, one for each check
  that failed. The hub is DOWN when no server answers or the JetStream
  meta group has no leader. It is DEGRADED when a server does not answer
  or falls behind, a server's storage is 80% full, a project's stream has
  no leader or a replica behind, the console's consumer of a project's
  stream is missing or has a message unacked for more than 5 minutes, a
  probe of `holos-provision` fails, no site is connected while projects
  have active agents, or a read fails. `hub.proto` lists the rules.
- `read_time`, `meta_leader` and `meta_cluster_size`.
- `servers`: each server's version, JetStream, storage used and reserved
  against its limit, memory, connections, routes, its place in the meta
  group, its round trip and its start.
- `streams`: each stream's leader, replicas, messages and bytes against
  its `max_bytes`, with the project it is for.
- `consumers`: the console's consumer of each project's stream, with its
  pending and unacked counts and the time of its oldest unacked message.
- `project_connections`: the agents and WebSocket connections of each
  live project, beside its active agents.
- `recent_refusals`: the newest 20 refusals of mints, in every project.
- `enroll_probe` and `provision_health_probe`: the public and the private
  probe of `holos-provision`.

Nothing else changed.

### v0.17.0

Each project shows its agents through the whole enrollment, and an owner
can see why one was cut off. This adds, all output only:

- `Agent.last_seen_time` (19): when the hub last saw the agent's site, the
  newest of its registrations, its first connect and its usage snapshots.
- `Agent.ConnectionState` and `Agent.connection_state` (20), computed when
  the server reads the agent: `NOT_SEEN`, an active agent whose site the
  hub never saw; `CONNECTED`, seen in the last 15 minutes; `STALE`, seen
  but not in the last 15 minutes; and `REVOKED`. A Machine Room site
  registers every 5 minutes, so 15 minutes is 3 missed registrations. A
  client that waits for a new site polls until `CONNECTED`.
- `Agent.DeliveryMode` and `Agent.delivery_mode` (21): `OVER_THE_AIR` or
  `CHANGE_TICKET`, from the fact `machine_room.additional_facts.delivery_mode`
  of the site's newest registration, `over_the_air` or `change_ticket`.
  Unset until a site reports it.
- `Agent.RevokeReason` and `Agent.revoke_reason` (22): `REVOKED_BY_USER`,
  `REPLACED_BY_NEW_AGENT`, `PROJECT_DELETED` or `TOKEN_CANCELLED`. Unset
  while the agent is active, or when it was revoked before the console kept
  why.
- `Agent.revoker` (23) and `Agent.revoker_email` (24): who revoked the agent
  with `RevokeAgent`. Empty for any other reason.
- `Agent.staff_revoker` (25): the revoker was Holos staff, acting as staff.
  Then `revoker` and `revoker_email` are empty, so that no staff member is
  named to a customer.
- `Project.active_agent_count` (11): the number of the project's active
  agents, which `DeleteProject` with force revokes.

Nothing else changed but comments.

### v0.16.0

A NATS key is never given to a second agent, and a revoked agent's token
cannot mint again. This adds:

- `ProvisioningRefusal.Reason` gains `REASON_KEY_IN_USE` (8): the site's
  NATS public key is another agent's, a revoked one included.
  `MintAgentUser` refuses it with PERMISSION_DENIED. To enroll again, the
  site deletes its NATS key so that it makes a new one.
- `REASON_IDENTITY_MISMATCH` (9): a mint on a BOUND token with the bound
  key but another identity. `MintAgentUser` refuses it with
  PERMISSION_DENIED.

`MintAgentUser` now checks these as steps 9 and 10. A mint on a BOUND token
whose agent is no longer active is refused with `CANCELLED`.
`RevokeAgent` cancels the agent's BOUND token in the same change. Nothing
else changed but comments.

### v0.15.0

A Machine Room site enrolls as a project's agent with a provisioning
token. This adds:

- `ProvisioningTokenService` and the `ProvisioningToken` resource,
  `projects/{project}/provisioningTokens/{provisioning_token}`, in
  `provisioning_token.proto`: Get, List, Create and a custom Cancel. Only
  the project's owners create tokens; owners and Holos staff cancel them.
  A site must bind a token within 10 minutes, creating one cancels the
  project's ACTIVE or BOUND token, and only Create returns the token
  itself. A token's states are ACTIVE, BOUND, SPENT, CANCELLED and
  EXPIRED. Cancel is idempotent on a CANCELLED token.
- `ProvisioningRefusal`, which says why the console refused a mint. A token
  keeps its 20 newest refusals in `refusals`, and counts them all in
  `refusal_count`.
- The package `holos.console.provisioning.v1`, with `ProvisioningService`
  and its one method, `MintAgentUser`. The provisioning helper calls it over
  Fly's private network. It has no HTTP bindings, and the console serves it
  on no public host. Its response holds `user_jwt`, which carries no expiry,
  and `server_claims_expire_time`, which the helper sends as Choria's
  `server_claims.exp`.
- `Agent` gains `identity` (15), `public_nkey` (16), `provisioning_token`
  (17) and `first_connect_time` (18), all output only.

The console now revokes a project's previous agent when the new agent's
site first connects to the hub, not when it enrolls. `DeleteProject`
cancels the project's ACTIVE or BOUND token. Nothing else existing changed
but comments.

### v0.14.0

The usage snapshot and the directive now say how a Machine Room agent
carries them over the Holos hub: the submission subject
`holos.console.usage`, the backend subject the console reads, the
`holos.console.agents.{agent}.directive` key of the project's `CONFIG`
bucket, and protobuf JSON as the encoding. The console writes the directive
rather than answering each snapshot, so
`ReportUsageSnapshotResponse.usage_snapshot` is the last snapshot the server
accepted, a reused `request_id` is ignored, and a paused agent's empty
snapshots only show that it runs. A stopped agent ignores directives until
its Pod restarts, then reads its directive again rather than sending a
snapshot. No message, field or number changed.

### v0.13.0

The console no longer enrolls agents. A new agent enrolls through a
different system, which carries its reports, so `holos.console.v1` drops its
enrollment and the signed transport that went with it:

- `EnrollmentTokenService` and the `EnrollmentToken` resource are removed,
  with `enrollment_token.proto`.
- `ClusterAgentService` is removed, with both its methods,
  `ExchangeEnrollmentToken` and `ReportUsageSnapshot`, and the messages
  `ExchangeEnrollmentTokenRequest` and `ExchangeEnrollmentTokenResponse`.
  Both methods were authenticated only by the agent's Ed25519 signature,
  which goes too.
- `Agent` loses `public_key` (4), `key_id` (5) and `enrollment_token` (6),
  which only enrollment set. Their numbers and names are reserved.

`ReportUsageSnapshotRequest`, the usage snapshot, and
`ReportUsageSnapshotResponse`, the directive, stay as plain messages, with
the same names and fields, for the new agent to carry. `Agent`,
`AgentService` (Get, List, Update of `reporting_mode`, Revoke),
`last_usage_snapshot`, `reporting_state` and `reporting_mode` stay.
`DeleteProjectRequest.force` now only revokes the active agent.

A client that calls a removed service or reads a removed field must stop
doing so.

### v0.11.0

An agent reports its previews by state, as well as the total that bills:

- `ReportUsageSnapshotRequest` gains `ready_preview_count` (7),
  `progressing_preview_count` (8), `sleeping_preview_count` (9) and
  `failed_preview_count` (10). Progressing is Creating, Updating, or a
  state not set yet or unknown.
- `UsageSnapshot`, the agent's `last_usage_snapshot`, gains the same four,
  as fields 5 to 8.

`active_preview_count` stays the count that bills: every preview Stack not
being deleted, whatever its state, Sleeping and Failed included.
Preview-hours are added up from it alone. It is the sum of the four. An
agent that sends none of the four, as older agents do, still works: the
server stores them as 0. When any of the four is set and they do not add up
to `active_preview_count`, the server refuses the snapshot with
INVALID_ARGUMENT.

`QueryProjectUsageResponse` holds no counts of the moment; they are in the
active agent's `last_usage_snapshot`.

### v0.10.0

The console can tell an agent to report, pause or stop:

- `Agent.ReportingMode`, an enum with `REPORTING_MODE_UNSPECIFIED`,
  `REPORTING_MODE_REPORT`, `REPORTING_MODE_PAUSE` and
  `REPORTING_MODE_STOP`. Unset means report, so an agent that does not know
  it keeps working.
- `Agent.reporting_mode`, field 14, which people set.
- `ReportUsageSnapshotResponse.reporting_mode`, field 3, which tells the
  agent the mode.
- `AgentService.UpdateAgent` and `UpdateAgentRequest`, which change only
  `reporting_mode`. The project's owners, direct or inherited, and staff may
  call it; a revoked agent is refused with FAILED_PRECONDITION.

`Agent.reporting_mode` is not `Agent.reporting_state`, which the server
derives from the snapshots it received.

### v0.9.0

The product counts previews only, so `holos.console.v1` no longer carries
any other count of usage. The second count was removed, and its field
numbers are reserved: field 4 of `ReportUsageSnapshotRequest`, field 2 of
`UsageSnapshot` and field 2 of `QueryProjectUsageResponse`.

An agent that still sets field 4 is not refused; the server ignores the
field. A client that reads the removed fields must stop doing so.

## License

Apache 2.0. See [LICENSE](LICENSE).
