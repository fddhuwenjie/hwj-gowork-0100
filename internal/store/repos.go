package store

// Repos 聚合全部实体仓储，供服务层注入使用。
type Repos struct {
	Sections   *SectionRepo
	Gauges     *GaugeRepo
	Collectors *CollectorRepo
	Windows    *WindowRepo
	Env        *EnvRepo
	Baselines  *BaselineRepo
	Missing    *MissingRepo
	Anomalies  *AnomalyRepo
	Tasks      *TaskRepo
	Quality    *QualityRepo
	Jobs       *JobRepo
	Audit      *AuditRepo
	Overview   *OverviewRepo
}

// NewRepos 构造全部仓储。
func NewRepos() *Repos {
	return &Repos{
		Sections:   NewSectionRepo(),
		Gauges:     NewGaugeRepo(),
		Collectors: NewCollectorRepo(),
		Windows:    NewWindowRepo(),
		Env:        NewEnvRepo(),
		Baselines:  NewBaselineRepo(),
		Missing:    NewMissingRepo(),
		Anomalies:  NewAnomalyRepo(),
		Tasks:      NewTaskRepo(),
		Quality:    NewQualityRepo(),
		Jobs:       NewJobRepo(),
		Audit:      NewAuditRepo(),
		Overview:   NewOverviewRepo(),
	}
}
