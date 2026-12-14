package docker

import (
	"context"
	"sync"
	"time"
)

// TouchStatsSampler reuses the running IDs from the last list request. No
// Engine calls or waits for workers happen on the listing path.
func (m *Manager) TouchStatsSampler() {
	m.statsMu.Lock()
	defer m.statsMu.Unlock()
	m.lastAccess = time.Now()
	if !m.sampling && len(m.runningIDs) > 0 && m.baseCtx.Err() == nil {
		m.sampling = true
		go m.sampleLoop()
	}
}

func (m *Manager) sampleLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var previous map[string]cpuMemSample
	for {
		m.statsMu.Lock()
		if m.baseCtx.Err() != nil || time.Since(m.lastAccess) >= 45*time.Second || len(m.runningIDs) == 0 {
			m.sampling = false
			m.statsCache = nil
			m.runningIDs = nil
			m.statsMu.Unlock()
			return
		}
		ids := m.runningIDs
		m.statsMu.Unlock()
		current := m.samples(ids)
		cache := make(map[string]ContainerStats, len(current))
		for id, sample := range current {
			cache[id] = CalcCPUAndMemory(previous[id], sample)
		}
		m.statsMu.Lock()
		m.statsCache = cache
		m.statsMu.Unlock()
		previous = current
		select {
		case <-m.baseCtx.Done():
		case <-ticker.C:
		}
	}
}

func (m *Manager) samples(ids []string) map[string]cpuMemSample {
	var wg sync.WaitGroup
	var mu sync.Mutex
	result := make(map[string]cpuMemSample, len(ids))
	work := make(chan string)
	for range min(4, len(ids)) {
		wg.Go(func() {
			for id := range work {
				ctx, cancel := context.WithTimeout(m.baseCtx, 2500*time.Millisecond)
				var sample cpuMemSample
				err := m.call(ctx, "GET", "/containers/"+id+"/stats?stream=false&one-shot=true", &sample)
				cancel()
				if err == nil {
					mu.Lock()
					result[id] = sample
					mu.Unlock()
				}
			}
		})
	}
	for _, id := range ids {
		m.statsMu.Lock()
		idle := time.Since(m.lastAccess) >= 45*time.Second
		m.statsMu.Unlock()
		if idle || m.baseCtx.Err() != nil {
			break
		}
		work <- id
	}
	close(work)
	wg.Wait()
	return result
}
