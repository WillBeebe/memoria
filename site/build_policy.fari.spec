generator comma_gen
    kind int_range
    output Int64
    min_int -5000
    max_int 5000
end

property commas_always_well_formed
    forall n: Int64 from comma_gen
    invariant commas_invariants_ok(n)
    max_cases 24
    shrink_max_steps 4
end

scenario build_policy_boundaries
    entry format_with_commas
    seed 42
    event at 0ms call 5470
    assert ok build_policy_boundaries_ok() == true "comma grouping including -999/-1000/MinInt64/MaxInt64 matches Go formatWithCommas"
end
