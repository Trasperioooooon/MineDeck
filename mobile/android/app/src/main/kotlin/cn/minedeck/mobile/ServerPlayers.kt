package cn.minedeck.mobile

/** 只处理固定版本的服务器事件。聊天中的同名短语不算进出服记录。 */
internal class ServerPlayers {
    private val names = linkedSetOf<String>()
    val online: Set<String> get() = names
    private val event = Regex("""^\[\d{2}:\d{2}:\d{2}] \[Server thread/INFO]: ([A-Za-z0-9_]{1,16}) (joined|left) the game$""")

    fun read(line: String) {
        val match = event.matchEntire(line) ?: return
        val (name, action) = match.destructured
        if (action == "joined") names.add(name) else names.remove(name)
    }

    fun reset() = names.clear()
}
