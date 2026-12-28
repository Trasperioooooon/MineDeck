import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate, UIDocumentPickerDelegate {
  private var keyReply: FlutterResult?

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    let channel = FlutterMethodChannel(
      name: "cn.minedeck.mobile/key", binaryMessenger: engineBridge.applicationRegistrar.messenger())
    channel.setMethodCallHandler { [weak self] call, result in
      guard call.method == "pick" else {
        result(FlutterMethodNotImplemented)
        return
      }
      guard let self = self, self.keyReply == nil,
        let root = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene })
          .first(where: { $0.activationState == .foregroundActive })?.windows
          .first(where: { $0.isKeyWindow })?.rootViewController, root.presentedViewController == nil
      else {
        result(FlutterError(code: "busy", message: nil, details: nil))
        return
      }
      self.keyReply = result
      // 以打开模式访问所选文档，无需把私钥导入应用的文件夹。
      let picker = UIDocumentPickerViewController(documentTypes: ["public.data"], in: .open)
      picker.delegate = self
      root.present(picker, animated: true)
    }
  }

  func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
    keyReply?(nil)
    keyReply = nil
  }

  func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
    guard let reply = keyReply else { return }
    keyReply = nil
    guard let url = urls.first else {
      reply(nil)
      return
    }
    DispatchQueue.global(qos: .userInitiated).async {
      let scoped = url.startAccessingSecurityScopedResource()
      defer { if scoped { url.stopAccessingSecurityScopedResource() } }
      let bytes = readKey(url)
      DispatchQueue.main.async {
        if let bytes = bytes {
          reply(FlutterStandardTypedData(bytes: bytes))
        } else {
          reply(FlutterError(code: "read", message: nil, details: nil))
        }
      }
    }
  }
}

// 从文档提供方读取时使用后台队列，避免阻塞界面。
private func readKey(_ url: URL) -> Data? {
  guard url.isFileURL, let stream = InputStream(url: url) else { return nil }
  stream.open()
  defer { stream.close() }
  var data = Data()
  var buffer = [UInt8](repeating: 0, count: 4096)
  while data.count <= 65536 {
    let n = stream.read(&buffer, maxLength: 4096)
    if n < 0 { return nil }
    if n == 0 { return data.isEmpty ? nil : data }
    data.append(contentsOf: buffer.prefix(n))
  }
  return nil
}
