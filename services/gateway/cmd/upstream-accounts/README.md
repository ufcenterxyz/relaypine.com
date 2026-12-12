# Initialize upstream accounts

Run the command inside the gateway's existing trusted environment, from
`services/gateway`. It reads the gateway's database configuration and encryption
key from the environment. Keep the output in a private operator record.

1. Run `go run ./cmd/upstream-accounts -status` to inspect existing membership
   without contacting providers. A populated directory always prevents another
   initialization, even if every account has since been unlinked.
2. Run `go run ./cmd/upstream-accounts` for a read-only preview. Review the
   key counts, anonymized references and group boundaries. A key reference is
   the first eight hexadecimal characters of the SHA-256 of its credential ID.
   Existing key-level funding labels or plans require separate review.
3. Run `go run ./cmd/upstream-accounts -apply "$approval"` with the exact
   preview digest. It repeats discovery and rejects changed credentials,
   endpoints or groupings. The transaction checks the inventory again,
   inserts a single settings record and reads the public account view back.
   Save the resulting revision and verify the view using `-status`.
4. If a rollback is needed before any directory edits, use
   `go run ./cmd/upstream-accounts -rollback "$original_revision"` with the
   revision from the original insert. A changed or missing record fails
   the comparison and remains untouched. After account edits, reconcile those
   changes before considering a rollback.

Preview and apply read the model catalog for configured official OpenAI
and Anthropic keys, including disabled credentials. These requests use each
key's configured proxy. They do not issue inference or query billing. Other
providers and keys without a usable organization ID receive independent
records. A failed metadata request stops the batch. No ownership type,
payment method, remaining credit or renewal date is inferred.

The directory uses the `settings` row with ID `upstream_accounts_v1`. Existing gateways ignore it. Deploy the gateway
before the console. Leave key-level labels in place for older clients.
Only the administrator snapshot includes the directory.
