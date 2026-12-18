package app

// LANFiles 局域网登录的设备在详情页「文件」里能不能读（浏览、查看、下载）、能不能写（上传、修改、删除）。
// 能写的一定能读：配置文件里只开了写（手改出来的）也按两个都开算。
func LANFiles() (read, write bool) {
	c := GetConfig()
	return c.LANFilesRead || c.LANFilesWrite, c.LANFilesWrite
}

// SetLANFiles 改局域网设备的文件权限，只改传了的那个（nil 不改）。打开写时读一起打开，关掉读时写一起关掉，
// 两个都传时以写的为准再推读（write=true 就 read=true；read=false 就 write=false，二者矛盾时关掉写）。返回改完以后的值。
func SetLANFiles(read, write *bool) (bool, bool, error) {
	c, err := UpdateConfig(func(c *Config) error {
		r, w := c.LANFilesRead || c.LANFilesWrite, c.LANFilesWrite
		if write != nil {
			w = *write
			if w {
				r = true
			}
		}
		if read != nil {
			r = *read
			if !r {
				w = false
			}
		}
		c.LANFilesRead, c.LANFilesWrite = r, w
		return nil
	})
	return c.LANFilesRead, c.LANFilesWrite, err
}
