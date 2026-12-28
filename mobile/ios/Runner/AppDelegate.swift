import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate, UIDocumentPickerDelegate,
  UIAdaptivePresentationControllerDelegate
{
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
      picker.presentationController?.delegate = self
    }
  }

  // 下拉关闭选择器同样算取消，不然下一次选择会一直报告忙。
  func presentationControllerDidDismiss(_ presentationController: UIPresentationController) {
    keyReply?(nil)
    keyReply = nil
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
      // iCloud 云盘里的文件可能还没有下载到本机，协调读取会先取回再打开。
      var bytes: Data?
      var problem: NSError?
      NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &problem) { ready in
        bytes = readKey(ready)
      }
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
  defer { for i in buffer.indices { buffer[i] = 0 } }
  while data.count <= 65536 {
    let n = stream.read(&buffer, maxLength: 4096)
    if n < 0 { return nil }
    if n == 0 { return data.isEmpty ? nil : data }
    data.append(contentsOf: buffer.prefix(n))
  }
  return nil
}
