# @sculdoc/client-go

## 0.6.0

No changes in this release.

## 0.5.0

No changes in this release.

## 0.4.0

### Minor Changes

- da0af04: Library templates have three more categories: `hr` (human resources), `legal` (legal and administrative) and `quality` (quality and industry).
- 9609771: New official clients for PHP and Go, versioned with the other four. PHP (`supscale/sculdoc-client`, PHP 8.2+): any PSR-18 HTTP client and PSR-17 factories (discovered when not given), streamed renders, jobs and batches polled with exponential backoff, data contracts, PDF and Word imports, one exception class per HTTP status with the stable code of the API and the request id, webhook verification, any other operation through `call` and `callJson`. Go (`github.com/Supscale/sculdoc-go`, Go 1.23+, no dependency outside the standard library): the same methods with a `context.Context`, `*APIError` matched by status with `errors.Is` (`ErrValidation`, `ErrRateLimit`…), `VerifyWebhook`, `Call` and `CallJSON`. Their models are generated from the OpenAPI document of the API. The other four clients are unchanged (same version, fixed group).
- 05f6947: **Open source under the Apache License 2.0.** The six official clients are now licensed under Apache-2.0 (formerly unlicensed): every package ships its `LICENSE` and `NOTICE` files, and declares the license in its metadata (`package.json`, `pyproject.toml`, `pom.xml`, `.csproj`, `composer.json`). The CLI and the GitHub action are free to use under their own license (`LICENSE` file), which allows using them, commercially included, but not modifying or reusing their code. The CLI (npm package and binaries) and the action now ship `THIRD_PARTY_NOTICES.md`, the licenses of the open source packages they bundle. Their metadata now links to their public repositories (`Supscale/sculdoc-node`, `sculdoc-python`, `sculdoc-java`, `sculdoc-dotnet`, `sculdoc-php`, `sculdoc-go`, `sculdoc-cli`) and shares one set of keywords.
  
  **Public registries.** The Python client is published on PyPI (`pip install sculdoc-client`), next to the TypeScript client and the CLI on npm. No change of behavior.
- 705c2fa: Retention chosen by the caller. Renders and jobs accept `retention`: `{ mode: 'days', days }` (bounded by the plan), `{ mode: 'until_download' }` (deleted after its first download, 24 hours at the latest) or `{ mode: 'none' }` (synchronous renders only: the PDF is handed back and never stored). Sculdoc always keeps the journal of the render, its manifest and the SHA-256 of the PDF. The rendered PDF exposes the retention applied (`x-sculdoc-retention`); `Render` and `Job` carry `retention` and `documentStored`; a document not kept answers `410 document.not_retained` with its render (the typed 410 error exposes it). The JSON response of a synchronous render has a nullable `document` and the PDF in `content` when it is not stored (breaking for code that assumed a document). Sculdoc Sign: `keepDocuments: false` keeps the evidence without the documents; the public verification says `documentRetained`. New error codes: `retention.legal_hold`, `retention.exceeds_plan`, `retention.mode_not_allowed`, `retention.async_none`, `retention.days_required`, `document.not_retained`, `sign.document_not_retained`. CLI: `sculdoc render --retention none|until_download|<days>` (with `--out`, a document not stored is written from the response), `sculdoc batch submit --retention until_download|<days>`, `sculdoc sign send --evidence-only`; the `--json` output of `render` has a nullable `document` and an optional `content`.
- b9f03d6: **Sculdoc Sign in every official SDK.** The TypeScript, Python, Java, C#, PHP and Go clients have the same Sign methods,
  named after the conventions of each language: create an envelope from any PDF (uploaded as multipart, its anchors
  `{{sign:<key>}}` placing the fields) or from a render by its id, with the verifications or the preset of each recipient,
  the type of document of the guide, `keepDocuments: false` to keep the evidence only; get, list and overview; send, set
  the fields of a draft, page images; remind, reassign an address, unblock the one-time codes, signing URL for a
  recipient your application identified, cancel, duplicate, delete a draft; download the final, prepared or original
  document, the evidence file and the appearance of a signature; the guide of the levels; and the public verification of
  a signed PDF (`verify`) or of a recorded digest (`verifyDigest`). Errors of Sign are the typed errors of each client with
  their `sign.*` code.
  
  Webhooks: the event types of Sign (`envelope.sent`, `envelope.viewed`, `recipient.signed`, `recipient.declined`,
  `envelope.completed`, `envelope.expired`, `envelope.canceled`) and of the seal mandates (`seal_mandate.*`) are listed,
  with a typed view of the payload of a Sign event and a way to tell one.
  
  Every client ships a second example, `send-for-signature`, run against the API in CI: a render sent for signature by
  its id, a PDF with anchors uploaded and sent, a signing URL, the journal and its chain, the public verification, the
  cancellation and a typed error.
  
  TypeScript: `sign.create` now uploads the PDF as multipart instead of base64 JSON (same signature; it also accepts a
  `Blob`); new `sign.appearance`, `sign.verify`, `sign.verifyDigest`, the `SignVerification`, `SignVerificationKind`,
  `SignPreset` and `SignWebhookData` types and `isSignEvent`.
