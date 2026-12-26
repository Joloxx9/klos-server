# Who is on screen: the analysis engine

`klos-onscreen` works out which cast members are on screen, and when, in one
video. The Kłos server runs it as a child process (`internal/onscreen`), on the
server itself or on a transcode node. It runs only on an Intel GPU: frames are
decoded and scaled through VAAPI and faces are found and compared through
OpenVINO. Without one it reports `gpu_unavailable`.

`XRay.Core` is copied from [jellyfin-xray](https://github.com/jobinlawrance/jellyfin-xray)
at `aa193e651ecf7f801c5a9c0bb22f38ae9e8ce470`, by its authors, under the GNU GPL
version 3 (`LICENSE`). Changes made for Kłos: the CPU, preview, renaming,
checkpoint and Jellyfin parts are removed, portraits come from memory, a source
may be an HTTP URL, and face pictures are taken while the video is watched.

On first use it downloads, into the data directory and checked against pinned
SHA-256 sums:

- InsightFace's `buffalo_l` face models (about 290 MB). **Their licence allows
  non-commercial use only**, so they are never part of the image.
- Intel's OpenVINO provider for ONNX Runtime (about 130 MB).
