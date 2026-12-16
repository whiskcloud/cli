package wakewindow

import "time"

const Confirm = 60 * time.Second

const Grace = SubnetQuarantine / 2

const SubnetQuarantine = 10 * time.Minute

const _ uint64 = uint64(Grace - Confirm - 1)

const _ uint64 = uint64(SubnetQuarantine - Grace - 5*time.Minute)
