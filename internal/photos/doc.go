// Package photos is the Kłos photo library: a library whose type is "photos"
// (librarykind.IsPhotos) holds photos and videos, Google Photos style. Its
// files never become catalog items, are never matched and have no metadata
// providers. The scanner here walks the library's folders into photo_assets,
// pairing Live Photos (a still with a short video of the same name) and
// detecting Motion Photos (a still with an MP4 embedded at its end), and the
// service answers the timeline, albums (the library's folders), thumbnails,
// originals and video streams.
package photos
