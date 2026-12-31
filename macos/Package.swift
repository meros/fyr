// swift-tools-version:5.9
// Fyr.app's shell (decision 0037): the menu bar, the window and the agent's
// registration. build.sh puts it into a bundle with fyr-host, fyr and fyrd.
import PackageDescription

// FyrOffers is what the app decides without AppKit (decision 0057): the lines
// it reads, what a notification shows, what a press sends. It needs only
// Foundation, so it also builds where there is no AppKit.
var targets: [Target] = [
  .target(name: "FyrOffers", path: "Sources/FyrOffers"),
  .testTarget(name: "FyrOffersTests", dependencies: ["FyrOffers"], path: "Tests/FyrOffersTests"),
]
#if os(macOS)
  targets += [
    .target(name: "FyrCore", dependencies: ["FyrOffers"], path: "Sources/FyrCore"),
    .executableTarget(name: "Fyr", dependencies: ["FyrCore", "FyrOffers"], path: "Sources/Fyr"),
    .testTarget(name: "FyrTests", dependencies: ["FyrCore"], path: "Tests/FyrTests"),
  ]
#endif

let package = Package(name: "Fyr", platforms: [.macOS(.v13)], targets: targets)
