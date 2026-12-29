package app

import "fto/internal/daemon"

type EventType = daemon.EventType
type Event = daemon.Event
type EventBus = daemon.EventBus
type TransferProgressEvent = daemon.TransferProgressEvent
type InboxUpdatedEvent = daemon.InboxUpdatedEvent
type PeersUpdatedEvent = daemon.PeersUpdatedEvent
type ErrorEvent = daemon.ErrorEvent
type TrustRequestEvent = daemon.TrustRequestEvent

const (
	EventTransferProgress = daemon.EventTransferProgress
	EventInboxUpdated     = daemon.EventInboxUpdated
	EventPeersUpdated     = daemon.EventPeersUpdated
	EventDaemonStatus     = daemon.EventDaemonStatus
	EventError            = daemon.EventError
	EventTrustRequest     = daemon.EventTrustRequest
)
