# Didox automation connector

Didox provides four server nodes and four polling triggers. An assigned person
uses the task inbox to sign, send, accept or reject a document with E-IMZO on
their computer.

## Configure the application

Set `AUTOMATION_DIDOX_BASEURL` to `https://testapi3.didox.uz` for sandbox or
`https://api-partners.didox.uz` for production. Set
`AUTOMATION_DIDOX_PARTNERTOKEN` from the environment's secret manager and use the
SDK's automation connection keyring. Didox issues separate partner tokens for
sandbox and production.

Set `AUTOMATION_DIDOX_SIGNINGORIGIN` to the HTTPS origin serving the same
application on the shared signing domain. Pass its domain-bound E-IMZO API key as
`AUTOMATION_DIDOX_EIMZOAPIKEY`. Applications using a structured configuration
provider can instead set `automation.didox.eimzoapikeys` as a map of hostnames
to keys. The browser supplies that domain key to its local E-IMZO application.
A person opening a task from another app domain follows a link and signs in
again there if needed. The deployment must preserve the browser-facing Host
header on the signing domain.

In local development the connector can use the application's origin and the
E-IMZO developer mode. For `accept`, E-IMZO 6.3.5 or later is required.

The poll interval defaults to two minutes, with a one-minute minimum.
Use `AUTOMATION_DIDOX_POLLINTERVAL` to configure it.

## Connect a company

Open **Settings → Integrations → Didox**. Enter the TIN or PINFL and select
password or E-IMZO. Enter the company's TIN separately when connecting on behalf
of a company. Choose the language used for documents returned by Didox.

Password authentication refreshes the token thirty minutes before expiry.
After a refused password, the connection needs new credentials before it can
log in again. A locked account shows the lock status and directs the
administrator to Didox support. E-IMZO sign-in expires after six hours and the
administrator signs in again to resume polling.

## Build a graph

| Node | Params besides `connection` | Result |
|---|---|---|
| `didox.create_draft` | `doctype`, `payload` (CEL object) | Draft reference. A lost response gives `outcome_unknown`. |
| `didox.update_draft` | `document_id`, `doctype`, `payload` (CEL object) | Updated draft reference. The document must still be a draft of the chosen type. |
| `didox.get_document` | `document_id` | Document reference, normalized status and Didox document JSON. |
| `didox.get_pdf` | `document_id`, optional `locale` | A private SDK upload reference and its size. A tenant user with Automations Read can download it under `/automations/attachments/{upload_id}`. If the same content is already stored outside the Didox namespace, the node returns `rejected`. |
| `didox.sign` | `document_id`, `actions`, `assignees`, optional `due_in` | A task with one outcome for each selected action, plus `timeout` when configured. The signed decision fields appear under `output.decisions[].fields`. |

Draft creation supports `000` (custom PDF), `002` (invoice), `005`
(completion certificate) and `007` (contract). For a custom document pass
`pdf_base64`, `name` and `partner_tin`, with optional `number`, `date` and
Didox document fields in `data`. The automation engine's payload limit also
applies when passing base64 through the graph. For the other types, pass the
document specified by Didox's JSON contract.

Use `send` for an outgoing draft. Use `accept` or `reject` for an incoming
document awaiting your signature. Rejection requires a comment and explicit
confirmation. Tab moves between the document links, key picker, comment, and
actions. Enter or Space activates a button. Escape closes the rejection
confirmation and returns focus to the rejection button.

The displayed details and print previews carry the revision reviewed before
E-IMZO opens. If the document changes, review the refreshed details before
signing. For an open task whose action is already reflected in Didox, use
**Record Didox status**. The workflow records the same outcome with
`fields.reconciled: true`. This records the observed provider state and leaves
out any unverified signer or rejection reason. Check `reconciled` before using
a decision as evidence of a signature.

A workflow deadline still applies to the local vote. Didox and the workflow
store commit independently. If Didox finishes after the task has closed, compare
the document's status in Didox with the workflow outcome before acting on it.

The first poll records the current document states. Later polls publish
`didox.document_received`, `didox.document_signed`,
`didox.document_rejected`, and `didox.document_cancelled`.
Each event carries the connection ID and document reference. Transition events
carry the previous status when a poll observed it. If a document reaches a
terminal status between polls, the event can have a null previous status.

Polling retains pending documents so a later transition can include their
previous status. If a connection exceeds the 1 MiB cursor limit, polling
keeps its last checkpoint and retries. To recover from a persistent overflow,
review the pending backlog with the tenant and complete or cancel obsolete
documents through the normal Didox workflow. As terminal documents age out of
the observation window, polling can resume from the saved checkpoint. A reset
would take a new baseline and skip events in the backlog.

The connector can fetch and cache the Didox banks, measures and regions catalogs
for a day per language through `Connector.ReferenceData`.

## Verify a deployment

The local browser test uses fake Didox and a fake E-IMZO desktop socket. To
verify the sandbox integration, use the owner-provisioned sandbox partner token
and a test certificate accepted by Didox. Open an assigned incoming-document
task, choose a key and accept it. Check that Didox reports the document as
signed and the automation records `accepted`. An unassigned user's attempt
must fail before it reaches Didox. Confirm the sandbox password refusal
response before running the same plan in production. The connector binds CMS
content and certificate identity to the prepared action and relies on Didox
for signature and certificate-chain trust. Confirm the provider's validation
guarantees for authorization, document signing and rejection with the sandbox
owner before enabling the connector in production.

- [Didox authentication](https://api-docs.didox.uz/ru/home)
- [Didox document endpoints](https://api-docs.didox.uz/ru/integrators-documents)
- [Didox document payloads](https://api-docs.didox.uz/ru/integrators-property-documents)
- [Didox E-IMZO protocol](https://api-docs.didox.uz/ru/integrators-eimzo)
