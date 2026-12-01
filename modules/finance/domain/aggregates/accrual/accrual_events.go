package accrual

type CreatedEvent struct {
	Result Accrual
}

type UpdatedEvent struct {
	Before Accrual
	Result Accrual
}

type CancelledEvent struct {
	Result Accrual
}

type DeletedEvent struct {
	Result Accrual
}

type AllocatedEvent struct {
	Allocation Allocation
	Accrual    Accrual
}

type DeallocatedEvent struct {
	Allocation Allocation
}
