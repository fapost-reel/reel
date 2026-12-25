import Foundation

// The one kind of address a press on a notification may open: Reel's own page on this Mac. Reel checks
// it in Go too; this is the check of who opens it.
func local(_ address: String) -> URL? {
    guard let url = URL(string: address), url.scheme == "http", url.user == nil, url.password == nil,
          let host = url.host, host == "localhost" || host == "127.0.0.1" || host.hasSuffix(".localhost")
    else { return nil }
    return url
}
