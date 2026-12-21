# Engineering Feedback & Lessons Learned

**Bottom line:** Keep Go code idiomatic, modular, and concise—avoid comment bloat, over-typing, and unnecessary struct mapping.

---

## Iteration 0 — Project Bootstrap Principles

- **Go Best Practices:** Use standard library idioms (`net/http`, `log/slog`, `errors`, `fmt.Errorf("...: %w", err)`), small interfaces, and explicit error handling.
- **Judicious Comments:** Comment *why* for non-obvious invariants (e.g., `libvips` C-memory bounds), never *what* the code already states. Keep docstrings brief and only on exported symbols where helpful.
- **Modularization & DRY:** Factor out shared helpers (e.g., JSON response encoding, validation helpers) instead of duplicating logic across handlers or packages.
- **Avoid Over-Typing & Mapping:** Do not introduce redundant DTO layers or 1:1 struct copies between packages when `internal/domain` types can be used directly without violating layer boundaries.
- **Iteration Discipline:** Append concrete feedback from each review/stage here before moving to the next stage.
