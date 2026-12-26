import Foundation
import UIKit

// TopDistUpdate.swift - drop this file into your iOS app target (iOS 16+, Swift 6 compatible).
//
// Usage (e.g. in AppDelegate or the root view controller's viewDidAppear):
//
//   TopDistUpdate.configure(
//       TopDistUpdate.Configuration(
//           baseURL: "https://dist.example.com",
//           installToken: "<token from TopDist Apps > Versions > App install token>"
//       )
//   )
//   Task { @MainActor in
//       try? await TopDistUpdate.checkAndPrompt()
//   }
//
// The install token is per app and can be rotated in the TopDist admin UI.
// Check-update is public and never exposes the IPA URL; the token is only sent
// to /api/app-install when the user actually taps Update.

public struct TopDistUpdateInfo: Sendable, Equatable {
    public let bundleID: String
    public let displayName: String
    public let latestVersion: String
    public let latestBuildNumber: String
    public let needsUpdate: Bool
    public let changelog: String
    public let releasedAt: String
}

public struct TopDistUpdateStrings: Sendable {
    public let title: String
    public let laterButton: String
    public let updateButton: String
    public let errorTitle: String
    public let okButton: String
    public let message: @Sendable (String, String) -> String

    public init(
        title: String = "Update Available",
        laterButton: String = "Later",
        updateButton: String = "Update",
        errorTitle: String = "Update Failed",
        okButton: String = "OK",
        message: @escaping @Sendable (String, String) -> String = { version, notes in
            notes.isEmpty
                ? "Version \(version) is available. Install it now?"
                : "Version \(version) is available.\n\n\(notes)"
        }
    ) {
        self.title = title
        self.laterButton = laterButton
        self.updateButton = updateButton
        self.errorTitle = errorTitle
        self.okButton = okButton
        self.message = message
    }
}

public enum TopDistUpdateError: Error, Sendable, LocalizedError {
    case notConfigured
    case invalidBaseURL
    case invalidResponse
    case serverError(String)
    case installationUnavailable(String)

    public var errorDescription: String? {
        switch self {
        case .notConfigured:
            return "TopDist is not configured. Call TopDistUpdate.configure first."
        case .invalidBaseURL:
            return "TopDist baseURL must be an HTTPS URL."
        case .invalidResponse:
            return "Unexpected response from TopDist server."
        case .serverError(let message):
            return "TopDist server error: \(message)"
        case .installationUnavailable(let message):
            return "Cannot start installation: \(message)"
        }
    }
}

public enum TopDistUpdate {
    public struct Configuration: Sendable {
        public let baseURL: String
        public let bundleID: String
        public let installToken: String

        public init(
            baseURL: String,
            bundleID: String = Bundle.main.bundleIdentifier ?? "",
            installToken: String
        ) {
            self.baseURL = baseURL
            self.bundleID = bundleID
            self.installToken = installToken
        }
    }

    @MainActor public static var configuration: Configuration?
    @MainActor public static var strings = TopDistUpdateStrings()

    @MainActor
    public static func configure(_ configuration: Configuration, strings: TopDistUpdateStrings? = nil) {
        self.configuration = configuration
        if let strings {
            self.strings = strings
        }
    }

    @MainActor
    public static func checkAndPrompt(
        presentingFrom controller: UIViewController? = nil,
        currentVersion: String? = nil,
        currentBuildNumber: String? = nil,
        onError: (@MainActor @Sendable (Error) -> Void)? = nil
    ) async throws {
        guard let config = configuration else { throw TopDistUpdateError.notConfigured }
        let version = currentVersion ?? Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
        let buildNumber = currentBuildNumber ?? Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String
        let info = try await check(
            baseURL: config.baseURL,
            bundleID: config.bundleID,
            currentVersion: version,
            currentBuildNumber: buildNumber
        )
        guard info.needsUpdate else { return }
        await present(info, from: controller, config: config, onError: onError)
    }

    public static func check(
        baseURL: String,
        bundleID: String = Bundle.main.bundleIdentifier ?? "",
        currentVersion: String? = nil,
        currentBuildNumber: String? = nil,
        session: URLSession = .shared
    ) async throws -> TopDistUpdateInfo {
        guard let base = validatedBaseURL(baseURL) else { throw TopDistUpdateError.invalidBaseURL }
        guard var components = URLComponents(url: base.appendingPathComponent("api/check-update"), resolvingAgainstBaseURL: false) else {
            throw TopDistUpdateError.invalidBaseURL
        }
        var items = [URLQueryItem(name: "bundle_id", value: bundleID)]
        if let currentVersion {
            items.append(URLQueryItem(name: "version", value: currentVersion))
        }
        if let currentBuildNumber, !currentBuildNumber.isEmpty {
            items.append(URLQueryItem(name: "build", value: currentBuildNumber))
        }
        components.queryItems = items
        guard let url = components.url else { throw TopDistUpdateError.invalidBaseURL }

        let (data, response) = try await session.data(from: url)
        try validate(response)
        let payload = try JSONDecoder().decode(CheckResponse.self, from: data)
        return TopDistUpdateInfo(
            bundleID: payload.bundle_id,
            displayName: payload.display_name,
            latestVersion: payload.latest_version,
            latestBuildNumber: payload.latest_build_number,
            needsUpdate: payload.needs_update,
            changelog: payload.changelog,
            releasedAt: payload.released_at
        )
    }

    @MainActor
    public static func openInstall(
        baseURL: String,
        bundleID: String = Bundle.main.bundleIdentifier ?? "",
        installToken: String,
        session: URLSession = .shared
    ) async throws {
        guard let base = validatedBaseURL(baseURL) else { throw TopDistUpdateError.invalidBaseURL }
        guard var components = URLComponents(url: base.appendingPathComponent("api/app-install"), resolvingAgainstBaseURL: false) else {
            throw TopDistUpdateError.invalidBaseURL
        }
        components.queryItems = [
            URLQueryItem(name: "bundle_id", value: bundleID),
            URLQueryItem(name: "token", value: installToken)
        ]
        guard let url = components.url else { throw TopDistUpdateError.invalidBaseURL }

        let (data, response) = try await session.data(from: url)
        try validate(response)
        let payload = try JSONDecoder().decode(InstallResponse.self, from: data)
        guard let installURL = URL(string: payload.itms_url),
              UIApplication.shared.canOpenURL(installURL) else {
            throw TopDistUpdateError.installationUnavailable("invalid itms-services URL")
        }
        let opened = await UIApplication.shared.open(installURL)
        guard opened else {
            throw TopDistUpdateError.installationUnavailable("iOS refused to open the install link")
        }
    }

    @MainActor
    private static func present(
        _ info: TopDistUpdateInfo,
        from controller: UIViewController?,
        config: Configuration,
        onError: (@MainActor @Sendable (Error) -> Void)?
    ) async {
        guard let presenter = topViewController(from: controller) else { return }
        let copy = strings
        let alert = UIAlertController(
            title: copy.title,
            message: copy.message(info.latestVersion, info.changelog),
            preferredStyle: .alert
        )
        alert.addAction(UIAlertAction(title: copy.laterButton, style: .cancel))
        alert.addAction(UIAlertAction(title: copy.updateButton, style: .default) { _ in
            Task { @MainActor in
                do {
                    try await openInstall(
                        baseURL: config.baseURL,
                        bundleID: config.bundleID,
                        installToken: config.installToken
                    )
                } catch {
                    if let onError {
                        onError(error)
                    } else if let errPresenter = topViewController(from: controller) {
                        let errAlert = UIAlertController(
                            title: copy.errorTitle,
                            message: error.localizedDescription,
                            preferredStyle: .alert
                        )
                        errAlert.addAction(UIAlertAction(title: copy.okButton, style: .default))
                        errPresenter.present(errAlert, animated: true)
                    }
                }
            }
        })
        presenter.present(alert, animated: true)
    }

    @MainActor
    private static func topViewController(from base: UIViewController?) -> UIViewController? {
        var controller = base
        if controller == nil {
            let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
            let keyWindow = scenes.flatMap { $0.windows }.first { $0.isKeyWindow }
            controller = keyWindow?.rootViewController
        }
        while let presented = controller?.presentedViewController {
            controller = presented
        }
        if let nav = controller as? UINavigationController {
            return nav.visibleViewController ?? nav
        }
        if let tab = controller as? UITabBarController {
            return tab.selectedViewController ?? tab
        }
        return controller
    }

    private static func validatedBaseURL(_ raw: String) -> URL? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let url = URL(string: trimmed), let scheme = url.scheme else { return nil }
        if scheme == "https" { return url }
        if scheme == "http", let host = url.host, host == "localhost" || host == "127.0.0.1" {
            return url
        }
        return nil
    }

    private static func validate(_ response: URLResponse) throws {
        guard let http = response as? HTTPURLResponse else { throw TopDistUpdateError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            throw TopDistUpdateError.serverError("HTTP \(http.statusCode)")
        }
    }

    private struct CheckResponse: Decodable {
        let bundle_id: String
        let display_name: String
        let latest_version: String
        let latest_build_number: String
        let needs_update: Bool
        let changelog: String
        let released_at: String
    }

    private struct InstallResponse: Decodable {
        let display_name: String
        let version: String
        let itms_url: String
        let page_url: String
        let expires_at: String
    }
}
