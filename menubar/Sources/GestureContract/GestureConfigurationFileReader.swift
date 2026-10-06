import Foundation
#if canImport(Darwin)
import Darwin
#elseif canImport(Glibc)
import Glibc
#endif

public enum GestureConfigurationFileReadResult: Sendable {
    case missing
    case document(GestureConfigurationDocument)
    case invalid(GestureConfigurationCodecError)
}

public enum GestureConfigurationFileReadError: Error, Equatable, Sendable {
    case invalidFileURL
    case notRegularFile
    case readFailed
}

/// Inspects a caller-selected import file without creating or changing state.
public enum GestureConfigurationFileReader {
    public static func read(from url: URL) throws -> GestureConfigurationFileReadResult {
        let host = url.host ?? ""
        // A local import authority must not carry credentials or a port.
        // Foundation can omit an encoded NUL from path; inspect its encoding once.
        guard url.isFileURL,
              host.isEmpty || host.lowercased() == "localhost",
              url.user == nil,
              url.password == nil,
              url.port == nil,
              url.query == nil,
              url.fragment == nil,
              let encodedPath = URLComponents(url: url, resolvingAgainstBaseURL: false)?.percentEncodedPath,
              !encodedPath.contains("%00"),
              !url.path.utf8.contains(0) else {
            throw GestureConfigurationFileReadError.invalidFileURL
        }

        return try url.withUnsafeFileSystemRepresentation { path -> GestureConfigurationFileReadResult in
            guard let path else {
                throw GestureConfigurationFileReadError.invalidFileURL
            }
            let descriptor = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
            guard descriptor >= 0 else {
                switch errno {
                case ENOENT:
                    return .missing
                case ELOOP:
                    throw GestureConfigurationFileReadError.notRegularFile
                default:
                    throw GestureConfigurationFileReadError.readFailed
                }
            }
            defer { _ = close(descriptor) }

            var attributes = stat()
            guard fstat(descriptor, &attributes) == 0 else {
                throw GestureConfigurationFileReadError.readFailed
            }
            guard attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG) else {
                throw GestureConfigurationFileReadError.notRegularFile
            }

            let maximumBytes = GestureConfigurationCodec.maximumDocumentBytes
            var data = Data()
            var buffer = [UInt8](repeating: 0, count: 64 * 1024)
            data.reserveCapacity(buffer.count)
            while true {
                let requested = min(buffer.count, maximumBytes + 1 - data.count)
                let count = buffer.withUnsafeMutableBytes { bytes in
                    #if canImport(Darwin)
                    return Darwin.read(descriptor, bytes.baseAddress, requested)
                    #elseif canImport(Glibc)
                    return Glibc.read(descriptor, bytes.baseAddress, requested)
                    #endif
                }
                if count < 0 {
                    if errno == EINTR { continue }
                    throw GestureConfigurationFileReadError.readFailed
                }
                if count == 0 { break }
                data.append(contentsOf: buffer.prefix(count))
                if data.count > maximumBytes {
                    return .invalid(.documentTooLarge)
                }
            }

            do {
                return .document(try GestureConfigurationCodec.decode(data))
            } catch let error as GestureConfigurationCodecError {
                return .invalid(error)
            } catch {
                throw GestureConfigurationFileReadError.readFailed
            }
        }
    }
}
