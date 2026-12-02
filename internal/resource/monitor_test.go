package resource_test

import (
	"testing"
	"wincmp/internal/resource"
)

func TestMonitorSnapshotAndCooldown(t *testing.T) {
	m := resource.NewAppResourceMonitor(nil)

	// 1. 先透過 GetCPUAndRAM 預熱快照
	_, totalRAM := m.GetCPUAndRAM()
	if totalRAM == 0 {
		t.Log("提示：當前環境下 Core RAM 為 0 MB，仍繼續驗證快照結構")
	}

	// 2. 立即呼叫 GetDetailedResourceUsage 應命中快照且不報錯
	dr1, err := m.GetDetailedResourceUsage()
	if err != nil {
		t.Fatalf("取得詳細資源失敗: %v", err)
	}
	if dr1.Services == nil {
		t.Errorf("Services map 不應為 nil")
	}

	// 3. 修改回傳的 Services map 不應污染內部快取（驗證深拷貝）
	dr1.Services["injected"] = resource.ServiceResource{Name: "fake"}
	dr2, err := m.GetDetailedResourceUsage()
	if err != nil {
		t.Fatalf("第二次取得詳細資源失敗: %v", err)
	}
	if _, exists := dr2.Services["injected"]; exists {
		t.Errorf("回傳物件修改不應影響內部快取快照")
	}

	// 4. 在 1 秒冷卻期內呼叫 force=true 應正常回傳且不報錯
	drForce, err := m.GetDetailedResourceUsageOpt(true)
	if err != nil {
		t.Fatalf("冷卻期內強制整理不應報錯: %v", err)
	}
	if drForce.Services == nil {
		t.Errorf("強制整理回傳 Services map 不應為 nil")
	}
}
