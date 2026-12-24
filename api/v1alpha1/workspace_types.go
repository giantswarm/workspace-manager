package v1alpha1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Workspace is a set of repositories, selected from one or more provider
// sources, that agent Sessions work on. It belongs to an Organization, whose
// members manage it; the workspace-manager writes the object, its volume and
// its sync Jobs.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=ws
// +kubebuilder:printcolumn:name="Organization",type=string,JSONPath=`.spec.organization`
// +kubebuilder:printcolumn:name="Last sync",type=date,JSONPath=`.status.lastSync.time`
// +kubebuilder:printcolumn:name="Result",type=string,JSONPath=`.status.lastSync.result`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type Workspace struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   WorkspaceSpec   `json:"spec"`
	Status WorkspaceStatus `json:"status,omitempty"`
}

// WorkspaceSpec is what a member chooses.
type WorkspaceSpec struct {
	// Organization owns the workspace: only its members read and write it.
	// It never changes, so a workspace cannot be moved out of an
	// Organization's reach.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="organization is immutable"
	Organization string `json:"organization"`

	// Sources select the workspace's repositories, one owner each.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=32
	// +listType=atomic
	Sources []Source `json:"sources"`

	// Sizing overrides the computed size of the workspace's volume, where its
	// StorageClass provisions a size. There is no cap.
	// +optional
	Sizing *Sizing `json:"sizing,omitempty"`
}

// Source is one owner's repositories on one provider instance. At least one
// selector picks repositories: names, a language filter or a topic filter.
//
// +kubebuilder:validation:XValidation:rule="(has(self.repositories) && size(self.repositories) > 0) || (has(self.filters) && ((has(self.filters.languages) && size(self.filters.languages) > 0) || has(self.filters.topics)))",message="a source needs at least one selector: repositories, filters.languages or filters.topics"
type Source struct {
	// Provider is the name of a provider instance the installation configures.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Provider string `json:"provider"`

	// Owner is the account on the provider: an organization or a user.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=255
	Owner string `json:"owner"`

	// Repositories are selected by name; a named repository counts even
	// when archived or a fork.
	// +kubebuilder:validation:MaxItems=1000
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=255
	// +listType=set
	// +optional
	Repositories []string `json:"repositories,omitempty"`

	// Filters select the owner's repositories by language and topics.
	// +optional
	Filters *Filters `json:"filters,omitempty"`

	// Exclude names repositories the filters would otherwise select.
	// +kubebuilder:validation:MaxItems=1000
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=255
	// +listType=set
	// +optional
	Exclude []string `json:"exclude,omitempty"`

	// IncludeArchived lets the filters select archived repositories.
	// +kubebuilder:default=false
	// +optional
	IncludeArchived bool `json:"includeArchived,omitempty"`

	// IncludeForks lets the filters select forks.
	// +kubebuilder:default=false
	// +optional
	IncludeForks bool `json:"includeForks,omitempty"`
}

// Filters select repositories by what the provider reports about them. A
// repository matches when it matches every filter set.
type Filters struct {
	// Languages selects repositories whose primary language is any of these.
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=64
	// +listType=set
	// +optional
	Languages []string `json:"languages,omitempty"`

	// Topics selects repositories by their topics.
	// +optional
	Topics *TopicFilter `json:"topics,omitempty"`
}

// TopicMatch is how a topic filter combines its topics.
// +kubebuilder:validation:Enum=any;all
type TopicMatch string

const (
	// TopicMatchAny selects a repository carrying any of the topics.
	TopicMatchAny TopicMatch = "any"
	// TopicMatchAll selects a repository carrying all of the topics.
	TopicMatchAll TopicMatch = "all"
)

// TopicFilter selects repositories carrying any, or all, of its topics.
type TopicFilter struct {
	// Match is any (the default) or all.
	// +kubebuilder:default=any
	// +optional
	Match TopicMatch `json:"match,omitempty"`

	// Names are the topics.
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=64
	// +listType=set
	Names []string `json:"names"`
}

// Sizing overrides the volume's computed size, where its StorageClass
// provisions one.
type Sizing struct {
	// Headroom replaces the computed headroom when larger.
	// +kubebuilder:validation:XValidation:rule="!quantity(string(self)).isLessThan(quantity('0'))",message="headroom must not be negative"
	// +optional
	Headroom *resource.Quantity `json:"headroom,omitempty"`

	// Minimum is the smallest size the volume gets.
	// +kubebuilder:validation:XValidation:rule="!quantity(string(self)).isLessThan(quantity('0'))",message="minimum must not be negative"
	// +optional
	Minimum *resource.Quantity `json:"minimum,omitempty"`
}

// SyncResult is how a sync ended.
// +kubebuilder:validation:Enum=Succeeded;Failed;NoChange
type SyncResult string

const (
	// SyncSucceeded fetched what changed.
	SyncSucceeded SyncResult = "Succeeded"
	// SyncFailed did not complete; the mirrors stay as they were.
	SyncFailed SyncResult = "Failed"
	// SyncNoChange found nothing changed since the last manifest.
	SyncNoChange SyncResult = "NoChange"
)

// SyncTrigger is what started a sync cycle. The enum also admits "schedule",
// which no cycle starts with any more: a cycle running at the upgrade
// records it when it ends.
// +kubebuilder:validation:Enum=change;request;retry;cleanup;deletion;sessionDeleted;schedule
type SyncTrigger string

const (
	// TriggerChange: the workspace's spec changed, or its volume was claimed
	// anew.
	TriggerChange SyncTrigger = "change"
	// TriggerRequest: sync_workspace asked for it.
	TriggerRequest SyncTrigger = "request"
	// TriggerRetry: the previous cycle failed.
	TriggerRetry SyncTrigger = "retry"
	// TriggerCleanup: a session directory's cleanup date came; the cycle
	// only cleans up the session directories and fetches nothing.
	TriggerCleanup SyncTrigger = "cleanup"
	// TriggerDeletion: the workspace is deleted; the cycle only cleans up
	// its session directories, until the last is gone and the volume goes
	// with the workspace.
	TriggerDeletion SyncTrigger = "deletion"
	// TriggerSessionDeleted: kagent no longer lists a Session with a
	// directory on the volume; the cycle only deletes the directories of
	// the deleted Sessions and fetches nothing.
	TriggerSessionDeleted SyncTrigger = "sessionDeleted"
)

// WorkspaceStatus is what the workspace-manager observed.
type WorkspaceStatus struct {
	// Conditions are the workspace's conditions: VolumeClaimed (the volume is
	// claimed from the installation's StorageClass; False names the missing
	// class) and Synced (the last sync cycle's outcome; Unknown while one
	// runs).
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the spec generation the last sync cycle started
	// for.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// LastSync is the last sync cycle's time and result.
	// +optional
	LastSync *LastSync `json:"lastSync,omitempty"`

	// ActiveSync is the sync Job running now.
	// +optional
	ActiveSync *ActiveSync `json:"activeSync,omitempty"`

	// Repositories are the repositories the last sync resolved, as
	// `<owner>/<name>`.
	// +listType=set
	// +optional
	Repositories []string `json:"repositories,omitempty"`

	// NeededSize is what the mirrors and the live session directories need.
	// +optional
	NeededSize *resource.Quantity `json:"neededSize,omitempty"`

	// VolumeSize is the volume's provisioned size; empty where the
	// StorageClass provisions none.
	// +optional
	VolumeSize *resource.Quantity `json:"volumeSize,omitempty"`

	// StoredSize is what the volume stores, measured at the last sync: the
	// mirrors the manifest records and the session directories.
	// +optional
	StoredSize *resource.Quantity `json:"storedSize,omitempty"`

	// GrewFrom is the volume's provisioned size before the last sync cycle
	// grew it; empty when that cycle did not grow it.
	// +optional
	GrewFrom *resource.Quantity `json:"grewFrom,omitempty"`

	// Volume is the workspace's read-write-many volume.
	// +optional
	Volume *VolumeRef `json:"volume,omitempty"`

	// Manifest names the ConfigMap holding the last sync's manifest.
	// +optional
	Manifest string `json:"manifest,omitempty"`

	// SessionDirectories are the session directories on the volume.
	// +listType=map
	// +listMapKey=sessionId
	// +optional
	SessionDirectories []SessionDirectory `json:"sessionDirectories,omitempty"`

	// Sessions mirrors SessionDirectories under its former field names.
	//
	// Deprecated: read sessionDirectories.
	// +listType=map
	// +listMapKey=session
	// +optional
	Sessions []DeprecatedSessionDirectory `json:"sessions,omitempty"`
}

// LastSync is a sync cycle's outcome.
type LastSync struct {
	// Time the cycle ended.
	Time metav1.Time `json:"time"`
	// Result of the cycle.
	Result SyncResult `json:"result"`
	// Trigger is what started the cycle.
	// +optional
	Trigger SyncTrigger `json:"trigger,omitempty"`
	// Job is the sync Job the cycle ran, empty for a cycle that ran none.
	// +optional
	Job string `json:"job,omitempty"`
	// Requests are the identifiers of the sync requests the cycle served,
	// ascending: those pending when it started.
	// +listType=atomic
	// +optional
	Requests []string `json:"requests,omitempty"`
	// Message says why a cycle failed.
	// +optional
	Message string `json:"message,omitempty"`
}

// ActiveSync is a running sync Job.
type ActiveSync struct {
	// Job is the sync Job's name, in the workspace's namespace.
	Job string `json:"job"`
	// StartedAt is when the controller started it.
	StartedAt metav1.Time `json:"startedAt"`
	// Trigger is what started the cycle.
	// +optional
	Trigger SyncTrigger `json:"trigger,omitempty"`
	// CleanupOnly says the Job fetches nothing: the selection did not
	// change, and it runs to clean up the session directories.
	// +optional
	CleanupOnly bool `json:"cleanupOnly,omitempty"`
	// Requests are the identifiers of the sync requests the cycle serves.
	// +listType=atomic
	// +optional
	Requests []string `json:"requests,omitempty"`
}

// VolumeRef is the volume as its CSI driver knows it.
type VolumeRef struct {
	// ClaimName is the PersistentVolumeClaim's name.
	ClaimName string `json:"claimName"`
	// Driver is the CSI driver.
	// +optional
	Driver string `json:"driver,omitempty"`
	// Handle is the CSI volume handle.
	// +optional
	Handle string `json:"handle,omitempty"`
}

// SessionDirectory is one Session's directory on the volume.
type SessionDirectory struct {
	// SessionID is the Session's id, the directory's name.
	SessionID string `json:"sessionId"`
	// Name is the Session's display name in kagent.
	// +optional
	Name string `json:"name,omitempty"`
	// Creator is the person who created the Session.
	// +optional
	Creator string `json:"creator,omitempty"`
	// Unknown is true for a directory whose Session kagent does not list:
	// it goes after the cleanup window from when a sync first found it.
	// +optional
	Unknown bool `json:"unknown,omitempty"`
	// Size measured at the last sync.
	// +optional
	Size *resource.Quantity `json:"size,omitempty"`
	// CleanupTime is when a directory whose Session kagent does not list is
	// deleted: the cleanup window (14 days by default) after a sync first
	// found it. A listed Session's directory has none: it stays while kagent
	// lists the Session, and goes at once, within the manager's session poll,
	// once the Session is deleted in kagent.
	// +optional
	CleanupTime *metav1.Time `json:"cleanupTime,omitempty"`
	// Error is why the last sync could neither measure nor delete the
	// directory: it stays, with the size measured before.
	// +optional
	Error string `json:"error,omitempty"`
}

// DeprecatedSessionDirectory is a SessionDirectory under its former field
// names.
type DeprecatedSessionDirectory struct {
	// Session is sessionDirectories[].sessionId.
	Session string `json:"session"`
	// +optional
	Name string `json:"name,omitempty"`
	// +optional
	Creator string `json:"creator,omitempty"`
	// +optional
	Unknown bool `json:"unknown,omitempty"`
	// +optional
	Size *resource.Quantity `json:"size,omitempty"`
	// CleanupAfter is sessionDirectories[].cleanupTime.
	// +optional
	CleanupAfter *metav1.Time `json:"cleanupAfter,omitempty"`
	// +optional
	Error string `json:"error,omitempty"`
}

// SetSessionDirectories records the session directories, under the deprecated
// field too.
func (s *WorkspaceStatus) SetSessionDirectories(dirs []SessionDirectory) {
	s.SessionDirectories, s.Sessions = dirs, nil
	for _, d := range dirs {
		s.Sessions = append(s.Sessions, DeprecatedSessionDirectory{Session: d.SessionID, Name: d.Name, Creator: d.Creator,
			Unknown: d.Unknown, Size: d.Size, CleanupAfter: d.CleanupTime, Error: d.Error})
	}
}

// AdoptDeprecatedSessions fills SessionDirectories from a status that only
// has the deprecated field, so that its directories are never taken for gone.
func (s *WorkspaceStatus) AdoptDeprecatedSessions() {
	if len(s.SessionDirectories) > 0 {
		return
	}
	for _, d := range s.Sessions {
		s.SessionDirectories = append(s.SessionDirectories, SessionDirectory{SessionID: d.Session, Name: d.Name, Creator: d.Creator,
			Unknown: d.Unknown, Size: d.Size, CleanupTime: d.CleanupAfter, Error: d.Error})
	}
}

// WorkspaceList is a list of Workspaces.
//
// +kubebuilder:object:root=true
type WorkspaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Workspace `json:"items"`
}
