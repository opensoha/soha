# Soha Go plugin SDK

A standalone, standard-library-only SDK for Go 1.27.4. It implements
`soha.plugin-rpc/v1` for a single supervisor session over a private subprocess
transport. Existing `object-storage/v1` drivers use the separate Contracts SDK.

```sh
GOWORK=off go test -race ./...
GOWORK=off go vet ./...
```

## Implement a plugin

Use the identity and declarations from the verified release. Register only the
operations you intend the supervisor to call. A handler receives an independent
context, optional JSON metadata, and a stream implementing `io.Reader` and
`io.Writer`. Return optional JSON response metadata. Use the call context for
I/O and stop promptly after cancellation.

```go
package main

import (
    "context"
    "encoding/json"
    "io"
    "log"
    "os"
    "os/signal"
    "syscall"

    sdk "github.com/opensoha/soha/plugin-sdk/go"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer stop()
    server, err := sdk.NewServer(sdk.ServerOptions{
        Identity: sdk.Identity{
            PluginID: "example.echo", Version: "1.0.0",
            ProtocolMajor: sdk.ProtocolMajor, Capabilities: []string{"echo"},
        },
    })
    if err != nil {
        log.Fatal(err)
    }
    err = server.RegisterAction("echo", func(_ context.Context, meta json.RawMessage, body io.ReadWriter) (json.RawMessage, error) {
        _, err := io.Copy(body, body)
        return meta, err
    })
    if err != nil {
        log.Fatal(err)
    }
    if err := server.Serve(ctx, os.Stdin); err != nil {
        log.Fatal(err)
    }
}
```

To expose a standard slot, include its constant in `Identity.Slots` and
register its interface before serving. The call name is the slot string.
A JSON object with the corresponding request fields is required. The runtime
checks the request envelope. Implementations own validation and permission
checks for operations and provider-specific parameters.

| Slot | Registration and request | Stream |
| --- | --- | --- |
| `storage.driver` | `RegisterStorageDriver(StorageDriver)`, `StorageRequest` | Read and write |
| `ai.auth-provider` | `RegisterAIAuthProvider(AIAuthProvider)`, `AIAuthRequest` | Read and write |
| `observe.signal-provider` | `RegisterObserveSignalProvider(ObserveSignalProvider)`, `SignalRequest` | Write |
| `identity.credential-broker` | `RegisterIdentityCredentialBroker(IdentityCredentialBroker)`, `CredentialRequest` | Metadata only |
| `network.proxy-engine` | `RegisterNetworkProxyEngine(NetworkProxyEngine)`, `ProxyRequest` | Read and write |

## Launch and call a plugin

1. Start a verified executable under the supervisor's subprocess policy. On
   Unix create an owned, private directory with mode `0700` and choose a socket
   path within it. For TCP use a literal loopback address and a dedicated port.
   Use `NewBootstrap` to generate a fresh launch secret and an ephemeral TLS
   leaf for TCP. Keep launch material in memory.
2. Pass `WriteBootstrap(stdin, bootstrap)` through the child's private stdin
   pipe and close that pipe. Use `bootstrap.ClientOptions(expectedIdentity)`
   and `Dial` once the listener is ready, retrying startup connection failures
   under a bounded supervisor context. TCP uses TLS 1.3 and verifies the exact
   certificate pin and validity window. The handshake checks the launch secret,
   plugin ID, version, major protocol, and exact slot and capability sets.
3. Use `Ping` or `HealthCheck` to check the process. Use `Open` to start a call,
   read and write concurrently when the action processes both directions, and
   call `CloseSend` after the last request byte. Read through the end of the
   response before calling `Result`, or read concurrently. Close unfinished
   calls to signal cancellation. Calls have a five-minute default deadline and
   a 24-hour upper bound when the caller supplies a deadline.
4. Use `Client.Drain(ctx)` for an orderly exit. It closes admission and waits for
   the server to acknowledge that the active handlers have returned. Keep
   reading any active streaming responses as the drain runs. Use
   `Server.Drain(ctx)` to initiate the same admission stop locally. A timed-out
   drain can be awaited again. Closing the session cancels active handlers.
   The supervisor owns process reaping and forced termination if a handler
   fails to honor cancellation.

Public errors use stable codes. Arbitrary handler errors and panics become
`action_failed`. Cancellation and deadline expiry expose the standard Go
context errors. Hosts still own authorization for user-facing operations and
should revalidate access before invoking plugin actions.

## Wire format

Each frame is a four-byte big-endian JSON length followed by one JSON object,
limited to 96 KiB. A `hello` carries `protocol`, `identity` and the base64 launch
`secret`. A `welcome` confirms the protocol and identity. No action is accepted
before this exchange.

Calls use increasing nonzero `id` values. The client sends `open` with an action
`name`, `timeoutNanos` and optional `meta`. An empty name is the health probe.
Both sides can send `data` containing base64 bytes in chunks up to 32 KiB. The
receiver returns `ack` to allow the next chunk in that direction. The client
sends `half` for request EOF or `cancel` to stop work. The server sends `end`
with optional response `meta` or a stable error `code`. Metadata is capped at
64 KiB and a session admits up to 64 active streams. The control frames
`drain` and `drained` carry no stream ID.

## Test a plugin

`sdktest.Start(t.Context(), server, expectedIdentity)` gives tests a client and
a server exit channel (`Done`) over an in-memory duplex connection. It
exercises the production handshake, dispatch, framing, flow control, and
lifecycle. Register cleanup with `t.Cleanup(func() { _ = harness.Close() })`.
Use `Client.Drain` and read `Done` to assert a graceful exit.

[Apache License 2.0](./LICENSE)
