package model

type FinanceCategory struct {
	ID         int64             `json:"id"`
	AppliesTo  string            `json:"appliesTo"`
	ParentID   *int64            `json:"parentId"`
	BuiltinKey *string           `json:"builtinKey"`
	Name       string            `json:"name"`
	Icon       *string           `json:"icon"`
	Color      *string           `json:"color"`
	SortOrder  int               `json:"sortOrder"`
	IsBuiltin  bool              `json:"isBuiltin"`
	IsDisabled bool              `json:"isDisabled"`
	Pinned     bool              `json:"pinned"`
	Children   []FinanceCategory `json:"children,omitempty"`
}

type FinanceCategoryInput struct {
	AppliesTo string  `json:"appliesTo"`
	ParentID  *int64  `json:"parentId"`
	Name      string  `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder int     `json:"sortOrder"`
}

type FinanceTag struct {
	Tag   string `json:"tag"`
	Count int    `json:"count,omitempty"`
}

type FinanceEntry struct {
	ID                  int64               `json:"id"`
	BookType            string              `json:"bookType"`
	OwnerUserID         *int64              `json:"ownerUserId"`
	OwnerName           string              `json:"ownerName,omitempty"`
	CreatedBy           int64               `json:"createdBy"`
	CreatedByName       string              `json:"createdByName,omitempty"`
	Domain              string              `json:"domain"`
	Direction           string              `json:"direction"`
	Stance              *string             `json:"stance"`
	CategoryID          *int64              `json:"categoryId"`
	CategoryName        string              `json:"categoryName,omitempty"`
	ParentCategoryName  string              `json:"parentCategoryName,omitempty"`
	ParentCategoryID    *int64              `json:"parentCategoryId,omitempty"`
	AmountCents         int64               `json:"amountCents"`
	RefundCents         int64               `json:"refundCents"`
	RefundDate          *string             `json:"refundDate"`
	EntryDate           string              `json:"entryDate"`
	EntryTime           *string             `json:"entryTime"`
	PaymentMethod       *string             `json:"paymentMethod"`
	BeneficiaryUserID   *int64              `json:"beneficiaryUserId"`
	BeneficiaryName     string              `json:"beneficiaryName,omitempty"`
	Merchant            *string             `json:"merchant"`
	Note                *string             `json:"note"`
	FestivalKey         *string             `json:"festivalKey"`
	ObjectType          *string             `json:"objectType"`
	ObjectID            *int64              `json:"objectId"`
	ObjectName          string              `json:"objectName,omitempty"`
	ObjectStatus        string              `json:"objectStatus,omitempty"`
	FavorReason         *string             `json:"favorReason"`
	ManualSettledAt     *int64              `json:"manualSettledAt"`
	ManualSettledBy     *int64              `json:"manualSettledBy"`
	Source              string              `json:"source"`
	RecurringTemplateID *int64              `json:"recurringTemplateId"`
	RecurringPeriodKey  *string             `json:"recurringPeriodKey"`
	Tags                []string            `json:"tags"`
	AttachmentCount     int                 `json:"attachmentCount"`
	Attachments         []FinanceAttachment `json:"attachments,omitempty"`
	TodoLinks           []FinanceTodoLink   `json:"todoLinks,omitempty"`
	SettleState         string              `json:"settleState,omitempty"`
	TodoSettledCount    int                 `json:"todoSettledCount,omitempty"`
	TodoTotalCount      int                 `json:"todoTotalCount,omitempty"`
	ExchangeState       string              `json:"exchangeState,omitempty"`
	SettledCents        int64               `json:"settledCents,omitempty"`
	OutstandingCents    int64               `json:"outstandingCents,omitempty"`
	CreatedAt           int64               `json:"createdAt"`
	UpdatedAt           int64               `json:"updatedAt"`
}

type FinanceEntryInput struct {
	BookType             string                `json:"bookType"`
	Domain               string                `json:"domain"`
	Direction            string                `json:"direction"`
	Stance               *string               `json:"stance"`
	CategoryID           *int64                `json:"categoryId"`
	AmountCents          int64                 `json:"amountCents"`
	RefundCents          int64                 `json:"refundCents"`
	RefundDate           *string               `json:"refundDate"`
	EntryDate            string                `json:"entryDate"`
	EntryTime            *string               `json:"entryTime"`
	PaymentMethod        *string               `json:"paymentMethod"`
	BeneficiaryUserID    *int64                `json:"beneficiaryUserId"`
	Merchant             *string               `json:"merchant"`
	Note                 *string               `json:"note"`
	FestivalKey          *string               `json:"festivalKey"`
	ObjectType           *string               `json:"objectType"`
	ObjectID             *int64                `json:"objectId"`
	FavorReason          *string               `json:"favorReason"`
	Tags                 []string              `json:"tags"`
	TodoMembers          []int64               `json:"todoMembers"`
	TodoTitle            *string               `json:"todoTitle"`
	TodoDueDate          *string               `json:"todoDueDate"`
	TodoDueTime          *string               `json:"todoDueTime"`
	SavingsAllocations   []FinanceSavingsAlloc `json:"savingsAllocations"`
	UpdateTemplateAmount bool                  `json:"updateTemplateAmount"`
}

type FinanceSavingsAlloc struct {
	GoalID      int64  `json:"goalId"`
	PeriodID    *int64 `json:"periodId"`
	AmountCents int64  `json:"amountCents"`
}

type FinanceAttachment struct {
	ID           int64  `json:"id"`
	EntryID      *int64 `json:"entryId,omitempty"`
	RecordID     *int64 `json:"recordId,omitempty"`
	StorageKey   string `json:"-"`
	OriginalName string `json:"originalName"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	CreatedBy    int64  `json:"createdBy"`
	CreatedAt    int64  `json:"createdAt"`
	URL          string `json:"url,omitempty"`
}

type FinanceTodoLink struct {
	ID           int64  `json:"id"`
	EntryID      int64  `json:"entryId"`
	MemberUserID int64  `json:"memberUserId"`
	MemberName   string `json:"memberName"`
	TaskID       int64  `json:"taskId"`
	SettledBy    *int64 `json:"settledBy"`
	SettledAt    *int64 `json:"settledAt"`
	TaskTitle    string `json:"taskTitle,omitempty"`
	TaskStatus   string `json:"taskStatus,omitempty"`
}

type FinanceExchangeLink struct {
	ID            int64  `json:"id"`
	TargetEntryID int64  `json:"targetEntryId"`
	SourceEntryID *int64 `json:"sourceEntryId"`
	AmountCents   int64  `json:"amountCents"`
	IsManual      bool   `json:"isManual"`
	CreatedBy     int64  `json:"createdBy"`
	CreatedAt     int64  `json:"createdAt"`
}

type FinanceRecurringTemplate struct {
	ID                 int64   `json:"id"`
	Name               string  `json:"name"`
	BookType           string  `json:"bookType"`
	OwnerUserID        *int64  `json:"ownerUserId"`
	CreatedBy          int64   `json:"createdBy"`
	CreatedByName      string  `json:"createdByName,omitempty"`
	Direction          string  `json:"direction"`
	CategoryID         int64   `json:"categoryId"`
	CategoryName       string  `json:"categoryName,omitempty"`
	AmountCents        int64   `json:"amountCents"`
	PaymentMethod      *string `json:"paymentMethod"`
	BeneficiaryUserID  *int64  `json:"beneficiaryUserId"`
	RecurUnit          string  `json:"recurUnit"`
	IntervalN          int     `json:"intervalN"`
	Weekday            *int    `json:"weekday"`
	DayOfMonth         *int    `json:"dayOfMonth"`
	MonthOfYear        *int    `json:"monthOfYear"`
	StartDate          string  `json:"startDate"`
	EndType            string  `json:"endType"`
	EndDate            *string `json:"endDate"`
	MaxOccurrences     *int    `json:"maxOccurrences"`
	AutoPost           bool    `json:"autoPost"`
	ReminderOffsetDays int     `json:"reminderOffsetDays"`
	Note               *string `json:"note"`
	Status             string  `json:"status"`
	PausedAt           *int64  `json:"pausedAt"`
	ResumeFloorDate    *string `json:"resumeFloorDate"`
	LastError          *string `json:"lastError"`
	LastAttemptAt      *int64  `json:"lastAttemptAt"`
	CreatedAt          int64   `json:"createdAt"`
	UpdatedAt          int64   `json:"updatedAt"`
}

type FinanceBudgetFestivalSetting struct {
	FestivalKey        string `json:"festivalKey"`
	Name               string `json:"name"`
	Enabled            bool   `json:"enabled"`
	DefaultAmountCents int64  `json:"defaultAmountCents"`
	IsLunar            bool   `json:"isLunar"`
}

type FinanceBudgetMonthFestival struct {
	FestivalKey string `json:"festivalKey"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	AmountCents int64  `json:"amountCents"`
	SpentCents  int64  `json:"spentCents"`
}

type FinanceBudgetMonth struct {
	Year                 int                          `json:"year"`
	Month                int                          `json:"month"`
	BaseCents            int64                        `json:"baseCents"`
	BaseSpentCents       int64                        `json:"baseSpentCents"`
	FestivalBudgetCents  int64                        `json:"festivalBudgetCents"`
	FestivalSpentCents   int64                        `json:"festivalSpentCents"`
	TotalBudgetCents     int64                        `json:"totalBudgetCents"`
	TotalSpentCents      int64                        `json:"totalSpentCents"`
	Festivals            []FinanceBudgetMonthFestival `json:"festivals"`
	IgnoredFestivalMarks int                          `json:"ignoredFestivalMarks"`
	IsPast               bool                         `json:"isPast"`
	IsFuture             bool                         `json:"isFuture"`
}

type FinanceBudgetSettings struct {
	BaseBudgetCents     int64                          `json:"baseBudgetCents"`
	Enabled             bool                           `json:"enabled"`
	RemindersEnabled    bool                           `json:"remindersEnabled"`
	FavorInStats        bool                           `json:"favorInStats"`
	ExcludedCategoryIDs []int64                        `json:"excludedCategoryIds"`
	Festivals           []FinanceBudgetFestivalSetting `json:"festivals"`
}

type FinanceSavingsGoal struct {
	ID             int64                   `json:"id"`
	OwnerUserID    int64                   `json:"ownerUserId"`
	OwnerName      string                  `json:"ownerName,omitempty"`
	CreatedBy      int64                   `json:"createdBy"`
	Name           string                  `json:"name"`
	TargetCents    int64                   `json:"targetCents"`
	Cycle          string                  `json:"cycle"`
	PerPeriodCents int64                   `json:"perPeriodCents"`
	StartDate      string                  `json:"startDate"`
	EndType        string                  `json:"endType"`
	EndDate        *string                 `json:"endDate"`
	Icon           *string                 `json:"icon"`
	Color          *string                 `json:"color"`
	Visibility     string                  `json:"visibility"`
	Note           *string                 `json:"note"`
	Status         string                  `json:"status"`
	EndedAt        *int64                  `json:"endedAt"`
	SavedCents     int64                   `json:"savedCents"`
	Periods        []FinanceSavingsPeriod  `json:"periods,omitempty"`
	Deposits       []FinanceSavingsDeposit `json:"deposits,omitempty"`
	CreatedAt      int64                   `json:"createdAt"`
	UpdatedAt      int64                   `json:"updatedAt"`
}

type FinanceSavingsGoalInput struct {
	OwnerUserID    *int64  `json:"ownerUserId"`
	Name           string  `json:"name"`
	TargetCents    int64   `json:"targetCents"`
	Cycle          string  `json:"cycle"`
	PerPeriodCents int64   `json:"perPeriodCents"`
	StartDate      string  `json:"startDate"`
	EndType        string  `json:"endType"`
	EndDate        *string `json:"endDate"`
	Icon           *string `json:"icon"`
	Color          *string `json:"color"`
	Visibility     string  `json:"visibility"`
	Note           *string `json:"note"`
}

type FinanceSavingsPeriod struct {
	ID           int64   `json:"id"`
	GoalID       int64   `json:"goalId"`
	PeriodKey    string  `json:"periodKey"`
	PeriodStart  string  `json:"periodStart"`
	PeriodEnd    string  `json:"periodEnd"`
	TargetCents  int64   `json:"targetCents"`
	SavedCents   int64   `json:"savedCents"`
	Status       string  `json:"status"`
	ManualStatus *string `json:"manualStatus"`
	ManualBy     *int64  `json:"manualBy"`
	ManualAt     *int64  `json:"manualAt"`
	FinalizedAt  *int64  `json:"finalizedAt"`
	GraceUntil   *int64  `json:"graceUntil"`
	LockedAt     *int64  `json:"lockedAt"`
	CreatedAt    int64   `json:"createdAt"`
	UpdatedAt    int64   `json:"updatedAt"`
}

type FinanceSavingsDeposit struct {
	ID              int64  `json:"id"`
	GoalID          int64  `json:"goalId"`
	PeriodID        *int64 `json:"periodId"`
	EntryID         int64  `json:"entryId"`
	DepositorUserID int64  `json:"depositorUserId"`
	DepositorName   string `json:"depositorName,omitempty"`
	AmountCents     int64  `json:"amountCents"`
	EntryDate       string `json:"entryDate,omitempty"`
	CategoryName    string `json:"categoryName,omitempty"`
	CreatedAt       int64  `json:"createdAt"`
}

type FinanceRecord struct {
	ID            int64                     `json:"id"`
	CategoryKey   string                    `json:"categoryKey"`
	Name          string                    `json:"name"`
	Content       string                    `json:"content,omitempty"`
	ContentMasked bool                      `json:"contentMasked,omitempty"`
	Note          *string                   `json:"note"`
	Visibility    string                    `json:"visibility"`
	SortOrder     int                       `json:"sortOrder"`
	CreatedBy     int64                     `json:"createdBy"`
	UpdatedBy     int64                     `json:"updatedBy"`
	Attachments   []FinanceRecordAttachment `json:"attachments,omitempty"`
	CreatedAt     int64                     `json:"createdAt"`
	UpdatedAt     int64                     `json:"updatedAt"`
}

type FinanceRecordAttachment struct {
	ID           int64  `json:"id"`
	RecordID     int64  `json:"recordId"`
	StorageKey   string `json:"-"`
	OriginalName string `json:"originalName"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
	CreatedBy    int64  `json:"createdBy"`
	CreatedAt    int64  `json:"createdAt"`
	URL          string `json:"url,omitempty"`
}

type FinanceRecordInput struct {
	CategoryKey string  `json:"categoryKey"`
	Name        string  `json:"name"`
	Content     string  `json:"content"`
	Note        *string `json:"note"`
	Visibility  string  `json:"visibility"`
	SortOrder   int     `json:"sortOrder"`
}

type AuditLog struct {
	ID          int64   `json:"id"`
	ActorUserID *int64  `json:"actorUserId"`
	ActorName   string  `json:"actorName,omitempty"`
	Action      string  `json:"action"`
	TargetType  string  `json:"targetType"`
	TargetID    *int64  `json:"targetId"`
	Summary     string  `json:"summary"`
	Metadata    *string `json:"metadata,omitempty"`
	RequestID   *string `json:"requestId,omitempty"`
	CreatedAt   int64   `json:"createdAt"`
}

type FinancePartySummary struct {
	ObjectType             string         `json:"objectType"`
	ObjectID               int64          `json:"objectId"`
	ObjectName             string         `json:"objectName"`
	ObjectStatus           string         `json:"objectStatus,omitempty"`
	HasRecords             bool           `json:"hasRecords"`
	PendingReceivableCents int64          `json:"pendingReceivableCents"`
	PendingPayableCents    int64          `json:"pendingPayableCents"`
	PendingFavorInCents    int64          `json:"pendingFavorInCents"`
	PendingFavorCount      int            `json:"pendingFavorCount"`
	SettledCount           int            `json:"settledCount"`
	Records                []FinanceEntry `json:"records"`
}
