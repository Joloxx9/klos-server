# Kłos

Kłos is a rebranded build of [Silo](https://github.com/Silo-Server/silo-server).
This branch carries upstream Silo, the owner's Silo fork patches
(`Joloxx9/silo-server`) and the Kłos features, and is merged from both by the
`klos-sync` automation (pull requests from the `upstream` and `silo-fork`
branches).

The brand is applied at build time only (`fork/apply-brand.sh`, run by
`.github/workflows/klos-image.yml`): product name, icons, wordmark, default
server name, the built-in plugin catalogs (`Joloxx9/klos-plugins`,
`Joloxx9/klos-community`).
Identifiers stay Silo's — plugin IDs, API paths, `X-Silo-*` headers, settings
keys and the database — so data, clients and plugins stay compatible and
upstream merges stay clean. Never commit the branded tree.

## Kłos features

- Photo libraries: `internal/photos`, `web/src/klos/photos`.
- Who is on screen: `internal/onscreen` (settings, queue, results),
  `engines/onscreen` (the analysis program), `web/src/klos/onscreen`. An
  administrator picks libraries and places under Admin › Playback › Who is on
  screen: this server, transcode nodes, or both. It runs only on an Intel GPU,
  so the container needs `/dev/dri`, and a node must run the Kłos image. The
  players show the names while paused. The InsightFace models it downloads are
  for non-commercial use only (`engines/onscreen/README.md`).

`fork/brand-src/` holds the icon and wordmark sources (SVG, Outfit SemiBold);
`fork/overlay/` the rendered files copied over the tree.

Image: `ghcr.io/joloxx9/klos-server:latest`.
