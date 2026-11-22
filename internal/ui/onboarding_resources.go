package ui

import "github.com/tcs76321/athanor/internal/config"

// hostReserveGiB is the fallback non-model reserve when the config does not
// set one. It covers the OS, apps, the Core, and the Podman VM.
const hostReserveGiB = 4.0

// budgetFor explains two independent memory budgets instead of adding Job Pod
// memory to host model memory. The host budget is the largest *configured
// persona* resident size against host RAM minus the operator's host reserve.
// The runtime budget is the Job Pod ceiling against the runtime allocation
// minus its own reserve. Installed-but-unused models do not enter either
// budget.
func budgetFor(roles []setupRole, models []setupModel, hw Hardware, res resourceView) modelBudget {
	hostBytes := hw.HostMemoryBytes
	runtimeBytes := hw.TotalMemoryBytes
	if hostBytes == 0 {
		hostBytes = runtimeBytes
	}
	if runtimeBytes == 0 {
		runtimeBytes = hostBytes
	}
	reserveMB := res.EffectiveHostReserveMB
	if reserveMB <= 0 {
		reserveMB = res.HostReserveMB
	}
	if reserveMB <= 0 {
		reserveMB = int(hostReserveGiB * 1024)
	}
	b := modelBudget{
		HostGiB:                 float64(hostBytes) / (1 << 30),
		RuntimeGiB:              float64(runtimeBytes) / (1 << 30),
		ReserveGiB:              float64(reserveMB) / 1024,
		ConfiguredReserveGiB:    float64(res.HostReserveMB) / 1024,
		PodGiB:                  float64(res.MemoryMB) / 1024,
		RuntimeReserve:          float64(res.ReserveMB) / 1024,
		ReserveClamped:          res.ReserveClamped,
		ReserveBelowRecommended: res.ReserveBelowRecommended,
		RecommendedReserveMB:    res.RecommendedReserveMB,
	}
	if b.HostGiB > b.RuntimeGiB {
		// A separate Podman VM is itself host memory. The reserve is meant to
		// cover it; surface a warning when it does not.
		b.VmGiB = b.RuntimeGiB
		b.ReserveBelowVM = res.ReserveBelowVM
		if b.RecommendedReserveMB == 0 {
			rec := int(b.VmGiB*1024) + 1024
			b.RecommendedReserveMB = ((rec + 255) / 256) * 256
		}
	}
	b.InferenceGiB = b.HostGiB - b.ReserveGiB
	if b.InferenceGiB < 0 {
		b.InferenceGiB = 0
	}
	b.FitLimitGiB = b.InferenceGiB
	if a := hw.Accelerator; a != nil {
		b.AccelName, b.AccelKind, b.AccelBackend = a.Name, a.Kind, a.Backend
		b.AccelUnified, b.AccelDevices, b.NPU = a.Unified, a.Devices, a.NPU
		b.VRAMGiB = float64(a.MemoryMiB) / 1024
		if !a.Unified && a.MemoryMiB > 0 {
			// Leave headroom for the display/compositor and other small GPU
			// users. The model budget is VRAM, not host RAM.
			reserve := b.VRAMGiB * 0.1
			if reserve < 0.5 {
				reserve = 0.5
			}
			if reserve > 2.0 {
				reserve = 2.0
			}
			b.GPUReserveGiB = reserve
			b.GPUBudgetGiB = b.VRAMGiB - reserve
			if b.GPUBudgetGiB < 0 {
				b.GPUBudgetGiB = 0
			}
			b.FitLimitGiB = b.GPUBudgetGiB
		}
	}
	b.RuntimeMaxGiB = b.RuntimeGiB - b.RuntimeReserve
	if b.RuntimeMaxGiB < 0 {
		b.RuntimeMaxGiB = 0
	}
	b.RuntimeFits = b.PodGiB <= b.RuntimeMaxGiB
	b.RuntimeHeadroom = b.RuntimeMaxGiB - b.PodGiB

	byName := make(map[string]setupModel, len(models))
	for _, m := range models {
		byName[m.Name] = m
	}
	for _, role := range roles {
		m, ok := byName[role.Model]
		if !ok {
			continue
		}
		if g := float64(m.SizeBytes) / (1 << 30); g > b.ModelGiB {
			b.ModelGiB = g
			b.Model = m.Name
			b.ModelMeasured = m.Measured
		}
	}
	b.ModelFitsHost = b.ModelGiB <= b.InferenceGiB
	b.ModelFits = b.ModelFitsHost
	if a := hw.Accelerator; a != nil && !a.Unified && b.GPUBudgetGiB > 0 {
		b.GPUFits = b.ModelGiB <= b.GPUBudgetGiB
		b.ModelFits = b.GPUFits
		if b.ModelGiB > b.GPUBudgetGiB {
			b.SpillGiB = b.ModelGiB - b.GPUBudgetGiB
		}
	}
	b.OverBy = b.ModelGiB + b.ReserveGiB - b.HostGiB
	b.Overcommit = b.HostGiB > 0 && b.OverBy > 0
	return b
}

// recommendedResources chooses the adaptive Job Pod ceiling and the internal
// sandbox knobs from the runtime capacity. CPU, /tmp, and PID values are
// derived, not operator fields; per-job sizing scales the ceiling by task
// capability. The operator-facing advice is to leave as much host memory free
// as possible for Ollama, which runs outside this runtime.
func recommendedResources(hw Hardware) resourceView {
	totalMB := int(hw.TotalMemoryBytes / (1 << 20))
	hostBytes := hw.HostMemoryBytes
	if hostBytes == 0 {
		hostBytes = hw.TotalMemoryBytes
	}
	minReserve, recReserve := 2048, 4096
	vmMB := int(hw.TotalMemoryBytes / (1 << 20))
	hostMB := int(hostBytes / (1 << 20))
	if vmMB > 0 && hostMB > vmMB {
		// macOS/Podman machine: the VM is a separate host-memory consumer.
		// The hard floor covers the VM; the recommendation leaves 1 GiB for
		// macOS, apps, and the Core above it.
		minReserve = vmMB
		recReserve = vmMB + 1024
		recReserve = ((recReserve + 255) / 256) * 256
		if hostMB > 1024 && recReserve > hostMB-1024 {
			recReserve = hostMB - 1024
			if recReserve < minReserve {
				recReserve = minReserve
			}
		}
	}
	res := resourceView{
		TotalMemoryGiB:         float64(hw.TotalMemoryBytes) / (1 << 30),
		HostMemoryGiB:          float64(hostBytes) / (1 << 30),
		FreeDiskGiB:            float64(hw.FreeDiskBytes) / (1 << 30),
		CPUs:                   hw.CPUs,
		MemoryMB:               4096,
		CPUsAllocated:          4,
		TmpfsMB:                2048,
		PidsLimit:              128,
		ReserveMB:              2048,
		HostReserveMB:          recReserve,
		MinHostReserveMB:       minReserve,
		EffectiveHostReserveMB: recReserve,
		RecommendedReserveMB:   recReserve,
	}
	res.OutsideRuntimeGiB = res.HostMemoryGiB - res.TotalMemoryGiB
	if res.OutsideRuntimeGiB < 0 {
		res.OutsideRuntimeGiB = 0
	}
	res.CPUsMax = float64(hw.CPUs)
	if res.CPUsMax < 1 {
		res.CPUsMax = 8
	}
	if res.CPUsMax > 16 {
		res.CPUsMax = 16
	}
	if totalMB > 0 {
		// Half the runtime is a safe ceiling for one sandbox while leaving
		// room for the Core and Podman; cap it so giant VMs do not produce
		// an 8 GiB+ sandbox by default.
		half := totalMB / 2
		if half > 8192 {
			half = 8192
		}
		if half < 2048 {
			half = 2048
		}
		res.MemoryMB = (half / 512) * 512
		res.MemoryMaxMB = totalMB - res.ReserveMB
	} else {
		res.MemoryMaxMB = 65536
	}
	if res.MemoryMaxMB < 1024 {
		res.MemoryMaxMB = 1024
	}
	if res.MemoryMaxMB > 65536 {
		res.MemoryMaxMB = 65536
	}
	if res.MemoryMB > res.MemoryMaxMB {
		res.MemoryMB = res.MemoryMaxMB
	}
	res.CPUsAllocated = res.CPUsMax
	if res.CPUsAllocated > 4 {
		res.CPUsAllocated = 4
	}
	if res.CPUsAllocated < 1 {
		res.CPUsAllocated = 1
	}
	tmp := res.MemoryMB / 4
	if tmp < 512 {
		tmp = 512
	}
	if tmp > 4096 {
		tmp = 4096
	}
	res.TmpfsMB = (tmp / 256) * 256
	return res
}

// currentResources starts from the adaptive recommendation and overlays the
// operator's persisted Job Pod limits, so the form shows what is actually in
// effect instead of snapping back to defaults after a restart.
func currentResources(hw Hardware, cfg *config.Config) resourceView {
	res := recommendedResources(hw)
	if cfg == nil {
		return res
	}
	if cfg.JobPod.MemoryMB > 0 {
		res.MemoryMB = cfg.JobPod.MemoryMB
	}
	if cfg.JobPod.CPUs > 0 {
		res.CPUsAllocated = cfg.JobPod.CPUs
	}
	if cfg.JobPod.TmpfsMB > 0 {
		res.TmpfsMB = cfg.JobPod.TmpfsMB
	}
	if cfg.JobPod.PidsLimit > 0 {
		res.PidsLimit = cfg.JobPod.PidsLimit
	}
	if cfg.Inference.HostReserveMB > 0 {
		res.HostReserveMB = cfg.Inference.HostReserveMB
	}
	if res.MemoryMB > res.MemoryMaxMB {
		res.MemoryMB = res.MemoryMaxMB
	}
	if res.CPUsAllocated > res.CPUsMax {
		res.CPUsAllocated = res.CPUsMax
	}
	if res.PidsLimit < 32 {
		res.PidsLimit = 32
	}
	if res.PidsLimit > 8192 {
		res.PidsLimit = 8192
	}
	// On macOS the Podman machine is a separate VM carved out of host RAM.
	// The host reserve is supposed to cover the OS, apps, the Core, and that
	// VM. Clamp a configured value below the VM floor instead of letting a
	// model budget pretend the VM is free; keep the recommendation visible.
	if res.MinHostReserveMB <= 0 {
		res.MinHostReserveMB = 2048
	}
	if res.RecommendedReserveMB <= 0 {
		res.RecommendedReserveMB = 4096
	}
	switch {
	case res.HostReserveMB < res.MinHostReserveMB:
		res.ReserveBelowVM = true
		res.ReserveClamped = true
		res.EffectiveHostReserveMB = res.MinHostReserveMB
	case res.HostReserveMB < res.RecommendedReserveMB:
		res.ReserveBelowRecommended = true
		res.EffectiveHostReserveMB = res.HostReserveMB
	default:
		res.EffectiveHostReserveMB = res.HostReserveMB
	}
	return res
}
