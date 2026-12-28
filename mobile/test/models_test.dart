import 'package:flutter_test/flutter_test.dart';
import 'package:minedeck_mobile/src/bridge.dart';
import 'package:minedeck_mobile/src/models.dart';
import 'package:minedeck_mobile/src/words.dart';

void main() {
  test('按备份体积选择显示单位，小文件不舍入为零', () {
    String label(num size) => Backup({'file': 'world.zip', 'sizeMb': size}).sizeLabel;
    expect(label(512 / (1 << 20)), '512 B');
    expect(label(0.25), '256.0 KB');
    expect(label(18.25), '18.3 MB');
    expect(label(1536), '1.5 GB');
  });
  test('二维码只接收管理源，拒绝令牌、脚本、用户信息和路径', () {
    expect(parseAddress(Access.lan, 'http://192.168.0.2:27333', scanned: true), 'http://192.168.0.2:27333');
    expect(parseAddress(Access.lan, '192.168.0.2'), 'http://192.168.0.2:27333');
    expect(parseAddress(Access.lan, '[fd12::1]:27333'), 'http://[fd12::1]:27333');
    expect(parseAddress(Access.lan, 'fd12::1'), 'http://[fd12::1]:27333');
    for (final text in [
      'http://example.com',
      'http://127.0.0.1:1',
      'http://192.168.0.2:0',
      'http://192.168.0.1:70000',
      'http://192.168.0.1/a',
      'http://192.168.0.1/..',
      'http://192.168.0.2?token=demo',
      'http://192.168.0.2/#token=demo',
      'http://user@192.168.0.3',
      'https://192.168.1.1@other.example',
      'http://192.168.0.2\\a',
      'javascript:alert(1)',
      'file:///test',
      'https://cloud.example',
      '192.168.0.2',
    ]) {
      expect(() => parseAddress(Access.lan, text, scanned: true), throwsA(isA<DeckError>()), reason: text);
    }
  });
  test('HTTPS 默认值、端口和主机名', () {
    expect(parseAddress(Access.https, 'panel.example'), 'https://panel.example');
    expect(parseAddress(Access.https, 'https://panel.example:443/'), 'https://panel.example');
    expect(parseAddress(Access.ssh, '[fd00::2]'), 'fd00::2');
    expect(() => parseAddress(Access.https, 'http://panel.example'), throwsA(isA<DeckError>()));
    expect(() => parseAddress(Access.ssh, 'https://panel.example'), throwsA(isA<DeckError>()));
  });
  test('玩家地址来源、空端口和断开的隧道', () {
    const lan = Profile(id: 'a', name: 'test', mode: Access.lan, address: 'http://10.0.2.2:27333');
    const cloud = Profile(id: 'b', name: 'cloud', mode: Access.https, address: 'https://panel.example');
    Game game(int port, {String status = 'running'}) =>
        Game.fromJson({'name': 's', 'port': 32100, 'connectPort': port, 'status': status});
    const empty = Addresses();
    expect(empty.forGame(lan, game(0)), isNull);
    expect(empty.forGame(cloud, game(25565)), isNull);
    expect(empty.forGame(lan, game(25565))?.value, '10.0.2.2:25565');
    const direct = Addresses(publicHost: 'play.example');
    expect(direct.forGame(cloud, game(25565))?.value, 'play.example:25565');
    const v6 = Addresses(publicHost: '2001:db8::5');
    expect(v6.forGame(cloud, game(1))?.value, '[2001:db8::5]:1');
    const linked = Addresses(tunnels: {'s': 'game.example:1234'});
    expect(linked.forGame(lan, game(0))?.value, 'game.example:1234');
    expect(linked.forGame(lan, game(25565, status: 'stopped')), isNull);
    expect(const Addresses(tunnels: {'s': 'invalid:x'}).forGame(cloud, game(25565)), isNull);
  });
  test('空列表和缺字段不崩溃', () {
    expect(Players({'online': null, 'whitelist': null}).online, isEmpty);
    expect(Addresses.fromJson({'lanIps': null}).lanIps, isEmpty);
    expect(Game.fromJson({'name': 's'}).status, 'unknown');
  });
  test('六种语言翻译完整，数字占位符一致', () {
    expect(languages.length, 6);
    for (final item in translations.entries) {
      expect(item.value.length, languages.length - 1, reason: item.key);
      for (final word in item.value) {
        expect(word.trim(), isNotEmpty, reason: item.key);
        expect(word.contains('{n}'), item.key.contains('{n}'), reason: item.key);
      }
    }
  });
}
