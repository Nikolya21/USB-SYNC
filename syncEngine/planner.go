package syncEngine

import "sort"

// BuildSyncPlan сравнивает деревья Source и Target и возвращает упорядоченный список операций.
func BuildSyncPlan(srcByPath, dstByPath map[string]FileEntry) []SyncOperation {
	var ops []SyncOperation
	var unmatchedSrc []FileEntry

	remainingDst := make(map[string]FileEntry, len(dstByPath))
	for k, v := range dstByPath {
		remainingDst[k] = v
	}

	// Сортируем ключи для детерминированного порядка операций
	srcKeys := make([]string, 0, len(srcByPath))
	for k := range srcByPath {
		srcKeys = append(srcKeys, k)
	}
	sort.Strings(srcKeys)

	// ПРОХОД 1: проверка файлов по совпадению относительного пути
	for _, relPath := range srcKeys {
		srcEntry := srcByPath[relPath]
		dstEntry, exists := remainingDst[relPath]
		if !exists {
			unmatchedSrc = append(unmatchedSrc, srcEntry)
			continue
		}

		delete(remainingDst, relPath)

		if srcEntry.ContentHash == dstEntry.ContentHash {
			ops = append(ops, SyncOperation{
				Action:  ActionSkip,
				RelPath: relPath,
				Entry:   srcEntry,
			})
		} else {
			ops = append(ops, SyncOperation{
				Action:  ActionUpdate,
				RelPath: relPath,
				Entry:   srcEntry,
			})
		}
	}

	// ПРОХОД 2: сбор осиротевших файлов из Target в карту по хешу содержимого
	dstKeys := make([]string, 0, len(remainingDst))
	for k := range remainingDst {
		dstKeys = append(dstKeys, k)
	}
	sort.Strings(dstKeys)

	orphanedByHash := make(map[[32]byte][]string)
	for _, oldPath := range dstKeys {
		dstEntry := remainingDst[oldPath]
		orphanedByHash[dstEntry.ContentHash] = append(orphanedByHash[dstEntry.ContentHash], oldPath)
	}

	// ПРОХОД 3: разделение ненайденных по пути файлов на Move (перенос) и Create (новый)
	for _, srcEntry := range unmatchedSrc {
		candidates := orphanedByHash[srcEntry.ContentHash]
		if len(candidates) > 0 {
			oldPath := candidates[0]
			orphanedByHash[srcEntry.ContentHash] = candidates[1:]

			ops = append(ops, SyncOperation{
				Action:  ActionMove,
				OldPath: oldPath,
				RelPath: srcEntry.RelPath,
				Entry:   srcEntry,
			})
		} else {
			ops = append(ops, SyncOperation{
				Action:  ActionCreate,
				RelPath: srcEntry.RelPath,
				Entry:   srcEntry,
			})
		}
	}

	// Остаток в orphanedByHash — файлы, которых больше нет в Source -> Delete
	for _, oldPath := range dstKeys {
		dstEntry := remainingDst[oldPath]
		candidates := orphanedByHash[dstEntry.ContentHash]
		if len(candidates) > 0 && candidates[0] == oldPath {
			orphanedByHash[dstEntry.ContentHash] = candidates[1:]
			ops = append(ops, SyncOperation{
				Action:  ActionDelete,
				RelPath: oldPath,
			})
		}
	}

	return ops
}
