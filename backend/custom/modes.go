package custom

import (
	"errors"
	"sync"
)

// CustomizationMode defines the boundary between Provider Remote Config and User customization (Invariant #11).
type CustomizationMode string

const (
	ModeFullProvider    CustomizationMode = "full_provider"
	ModePartialProvider CustomizationMode = "partial_provider"
	ModeUser            CustomizationMode = "user"
)

// ModeState describes the active customization mode and per-area edit permissions.
type ModeState struct {
	Mode              CustomizationMode `json:"mode"`
	ProviderLocked    bool              `json:"providerLocked"`
	CanEditBrand      bool              `json:"canEditBrand"`
	CanEditLocations  bool              `json:"canEditLocations"`
	CanEditProtocols  bool              `json:"canEditProtocols"`
	CanEditSettings   bool              `json:"canEditSettings"`
	SafeDefaultsReady bool              `json:"safeDefaultsReady"`
}

// ModeController enforces Full Provider / Partial Provider / User customization boundaries.
type ModeController struct {
	mu             sync.RWMutex
	mode           CustomizationMode
	providerLocked bool
}

// NewModeController initializes with default User customization mode (safe defaults enabled).
func NewModeController() *ModeController {
	return &ModeController{mode: ModeUser}
}

// State returns current mode and computed edit permissions.
func (c *ModeController) State() ModeState {
	c.mu.RLock()
	m := c.mode
	locked := c.providerLocked
	c.mu.RUnlock()

	st := ModeState{
		Mode:              m,
		ProviderLocked:    locked,
		SafeDefaultsReady: true,
	}
	switch m {
	case ModeFullProvider:
		st.CanEditBrand = false
		st.CanEditLocations = false
		st.CanEditProtocols = false
		st.CanEditSettings = false
	case ModePartialProvider:
		st.CanEditBrand = false
		st.CanEditLocations = true
		st.CanEditProtocols = true
		st.CanEditSettings = true
	default:
		st.CanEditBrand = true
		st.CanEditLocations = true
		st.CanEditProtocols = true
		st.CanEditSettings = true
	}
	return st
}

// SetMode changes customization mode unless locked by Provider Remote Config.
func (c *ModeController) SetMode(next CustomizationMode) (ModeState, error) {
	c.mu.Lock()
	if c.providerLocked {
		c.mu.Unlock()
		return c.State(), errors.New("customization: mode locked by provider policy")
	}
	switch next {
	case ModeFullProvider, ModePartialProvider, ModeUser:
		c.mode = next
	default:
		c.mode = ModeUser
	}
	c.mu.Unlock()
	return c.State(), nil
}

// ApplyProviderMode applies Provider Mode override + optional lock (Invariant #11/#14).
func (c *ModeController) ApplyProviderMode(m CustomizationMode, locked bool) ModeState {
	c.mu.Lock()
	switch m {
	case ModeFullProvider, ModePartialProvider, ModeUser:
		c.mode = m
	default:
		c.mode = ModePartialProvider
	}
	c.providerLocked = locked
	c.mu.Unlock()
	return c.State()
}
