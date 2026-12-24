generator pct_cnt
    kind int_range
    output Int64
    min_int 0
    max_int 100
end

property share_pct_in_range
    forall c: Int64 from pct_cnt
    invariant share_pct_bounded(c)
    max_cases 16
    shrink_max_steps 4
end

scenario memoria_site_boundaries
    entry share_pct_bounded
    seed 42
    event at 0ms call 50
    assert ok memoria_site_boundaries_ok() == true "half-up percentage rounding and ShouldAbstain decision tree match"
end
