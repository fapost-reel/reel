# Refund limit

Spec: .ai/specs/shop/ — Phase 1

## Goal

A refund never exceeds the payment.

## Scope

- `src/pay.py`

## Notes

| What can break | Test that shows it |
|---|---|
| A refund above the payment passes | `src/test_pay.py` |
