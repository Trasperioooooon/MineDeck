import Flutter
import UIKit
import XCTest

class RunnerTests: XCTestCase {

  func testPermissionPrompts() throws {
    let bundle = Bundle.main
    for identifier in ["zh-Hans", "en", "ja", "ko", "de", "fr"] {
      let url = try XCTUnwrap(bundle.url(
        forResource: "InfoPlist", withExtension: "strings", subdirectory: nil, localization: identifier))
      let data = try Data(contentsOf: url)
      let strings = try XCTUnwrap(
        PropertyListSerialization.propertyList(from: data, format: nil) as? [String: String])
      for name in ["NSCameraUsageDescription", "NSLocalNetworkUsageDescription"] {
        XCTAssertFalse(try XCTUnwrap(strings[name]).isEmpty, "\(identifier) \(name)")
      }
    }
  }

}
