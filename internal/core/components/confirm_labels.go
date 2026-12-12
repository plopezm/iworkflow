package components

import "context"

// ConfirmOKLabel is the translated text of the confirm button of the dialog that replaces window.confirm.
func ConfirmOKLabel(ctx context.Context) string { return msgConfirm.T(ctx) }

// CancelLabel is the translated text of the cancel button of the dialog that replaces window.confirm.
func CancelLabel(ctx context.Context) string { return msgCancel.T(ctx) }
