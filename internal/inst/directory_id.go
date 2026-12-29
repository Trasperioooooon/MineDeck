package inst

// DirectoryID 同一实例文件夹在设置可读和损坏时使用相同的本机编号，不暴露实际路径。
func (i *Instance) DirectoryID() string { return brokenID(i.Dir) }
