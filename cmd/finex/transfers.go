//go:build windows

package main

import "finex/internal/appcore"

// Transfers returns the questions, mirror offers, pairs and pair rules.
func (a *App) Transfers() (appcore.TransfersView, error) { return a.core.Transfers() }

// ConfirmPair pairs the two rows the user picked.
func (a *App) ConfirmPair(r appcore.PairRequest) (appcore.WriteResult, error) {
	return a.core.ConfirmPair(r)
}

// MirrorTo sends a row to a mirrored wallet and, when Remember is set,
// saves the choice as a pair rule.
func (a *App) MirrorTo(r appcore.MirrorRequest) (appcore.WriteResult, error) {
	return a.core.MirrorTo(r)
}

// NoneOfThese answers a question with "none of these".
func (a *App) NoneOfThese(rowID int64) (appcore.WriteResult, error) { return a.core.NoneOfThese(rowID) }

// Unpair undoes a pair.
func (a *App) Unpair(id int64) (appcore.WriteResult, error) { return a.core.Unpair(id) }

// RemovePairRule deletes a pair rule.
func (a *App) RemovePairRule(id int64) (appcore.WriteResult, error) {
	return a.core.RemovePairRule(id)
}
