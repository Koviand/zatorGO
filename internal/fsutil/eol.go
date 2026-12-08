// Package fsutil содержит небольшие файловые утилиты, общие для пакетов zator.
package fsutil

// NormalizeEOL возвращает копию data с Unix-оконцами строк (\n).
//
// go:embed захватывает байты рабочего дерева как есть: на Windows с
// core.autocrlf=true все текстовые assets/** проверяются с CRLF, и бинарник
// уносит их на роутер с \r\n — ломая shebang (`#!/bin/sh\r`), lua-паттерны
// и записи ipset. Нормализация на записи закрывает и уже собранные бинарники.
func NormalizeEOL(data []byte) []byte {
	if !hasCR(data) {
		return data
	}
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			continue // пропустить \r; \n будет добавлен на следующей итерации
		}
		out = append(out, data[i])
	}
	return out
}

func hasCR(data []byte) bool {
	for _, b := range data {
		if b == '\r' {
			return true
		}
	}
	return false
}