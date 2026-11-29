//go:build !windows

package main

// 托盘只有 Windows 有；其他平台编进来是空实现，保持跨平台构建不变。
func startTrayIfGUI() {}
