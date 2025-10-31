package simpleganty

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/erh/vmodutils"
	"go.viam.com/rdk/components/board"
	"go.viam.com/rdk/components/motor"
	sw "go.viam.com/rdk/components/switch"
	"go.viam.com/rdk/logging"
	"go.viam.com/rdk/resource"
	rdkutils "go.viam.com/rdk/utils"
)

var (
	Gantry = resource.NewModel("cjnj193", "simple-ganty", "gantry")
)

const defaultMotorPower = 0.5

// States defines the different states the arm can be in.
type States uint32

const (
	// Undefined
	Undefined States = 0
	// Home for when we want to run a "home" behavior. this will set the negative and positive limit switches.
	Home States = 1
	// Negative for when we are at the negative limit switch
	Negative States = 2
	// Positive for when we are at the positive limit switch
	Positive States = 3
	// CheckAgain for if we think are state machine is wrong
	CheckAgain States = 4
)

func (state States) String() string {
	switch state {
	case Home:
		return "calibrate"
	case Negative:
		return "negative limit"
	case Positive:
		return "positive limit"
	case CheckAgain:
		return "check state again"
	default:
		return "unknown arm location"
	}
}

func init() {
	resource.RegisterComponent(sw.API, Gantry,
		resource.Registration[sw.Switch, *Config]{
			Constructor: newSimpleGantyGantry,
		},
	)
}

type Config struct {
	Motor       string   `json:"motor"`
	Board       string   `json:"board"`
	LimitPins   []string `json:"limit_pins,omitempty"`
	NegLimitPin string   `json:"negative_limit_pin,omitempty"`
	PosLimitPin string   `json:"positive_limit_pin,omitempty"`
	MotorPower  float64  `json:"motor_power,omitempty"`
}

func (cfg *Config) getConvertedAttributes() rdkutils.AttributeMap {
	attrMap := rdkutils.AttributeMap{
		"motor":              cfg.Motor,
		"board":              cfg.Board,
		"limit_pins":         cfg.LimitPins,
		"negative_limit_pin": cfg.NegLimitPin,
		"positive_limit_pin": cfg.PosLimitPin,
		"MotorPower":         cfg.MotorPower,
	}
	return attrMap
}

// Validate ensures all parts of the config are valid and important fields exist.
// Returns implicit required (first return) and optional (second return) dependencies based on the config.
// The path is the JSON path in your robot's config (not the `Config` struct) to the
// resource being validated; e.g. "components.0".
func (cfg *Config) Validate(path string) ([]string, []string, error) {
	// Add config validation code here
	if cfg.Board == "" {
		return nil, nil, resource.NewConfigValidationFieldRequiredError(path, "board")
	}
	if cfg.Motor == "" {
		return nil, nil, resource.NewConfigValidationFieldRequiredError(path, "motor")
	}
	// check if either definition of limit pins are set
	if len(cfg.LimitPins) != 2 && (cfg.NegLimitPin == "" || cfg.PosLimitPin == "") {
		return nil, nil, resource.NewConfigValidationFieldRequiredError(path, "limit_pins")
	}
	// if both are set, make sure they are the same
	if len(cfg.LimitPins) == 2 && (cfg.NegLimitPin != "" && cfg.PosLimitPin != "") {
		if !slices.Contains(cfg.LimitPins, cfg.NegLimitPin) || !slices.Contains(cfg.LimitPins, cfg.PosLimitPin) {
			return nil, nil, fmt.Errorf("configured limit pins do not match: %v is different from [%v, %v]", cfg.LimitPins, cfg.PosLimitPin, cfg.NegLimitPin)
		}
	}
	if cfg.MotorPower < 0 || cfg.MotorPower > 1 {
		return nil, nil, fmt.Errorf("motor power must be between 0 and 1, got %v", cfg.MotorPower)
	}
	return []string{cfg.Board, cfg.Motor}, nil, nil
}

type simpleGantyGantry struct {
	resource.AlwaysRebuild

	name resource.Name

	logger          logging.Logger
	cfg             *Config
	b               board.Board
	limitSwitchPins []board.DigitalInterrupt
	pinMap          map[string]board.GPIOPin
	// ticksChan       chan board.Tick
	// ticksCancel     func()

	currState atomic.Uint32

	mu sync.Mutex
	m  motor.Motor
}

func newSimpleGantyGantry(ctx context.Context, deps resource.Dependencies, rawConf resource.Config, logger logging.Logger) (sw.Switch, error) {
	conf, err := resource.NativeConfig[*Config](rawConf)
	if err != nil {
		return nil, err
	}

	return NewGantry(ctx, deps, rawConf.ResourceName(), conf, logger)

}

func NewGantry(ctx context.Context, deps resource.Dependencies, name resource.Name, conf *Config, logger logging.Logger) (sw.Switch, error) {

	b, err := board.FromProvider(deps, conf.Board)
	if err != nil {
		return nil, err
	}
	m, err := motor.FromProvider(deps, conf.Motor)
	if err != nil {
		return nil, err
	}
	if conf.MotorPower == 0 {
		logger.Info("motor_power not set, using %v", defaultMotorPower)
		conf.MotorPower = defaultMotorPower
	}

	s := &simpleGantyGantry{
		name:   name,
		logger: logger,
		cfg:    conf,
		b:      b,
		m:      m,
	}
	if len(conf.LimitPins) != 2 {
		conf.LimitPins = []string{conf.NegLimitPin, conf.PosLimitPin}
	}
	s.pinMap = map[string]board.GPIOPin{}
	for _, pin := range conf.LimitPins {
		di, err := s.b.DigitalInterruptByName(pin)
		if err != nil {
			return nil, err
		}
		s.limitSwitchPins = append(s.limitSwitchPins, di)
		s.pinMap[di.Name()], err = s.b.GPIOPinByName(di.Name())
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *simpleGantyGantry) moveUntilHit(ctx context.Context, power float64) (string, error) {

	// setup interrupt stream
	ticksChan := make(chan board.Tick)
	ticksCtx, ticksCancelFunc := context.WithCancel(ctx)
	ticksCancel := ticksCancelFunc
	defer ticksCancel()
	err := s.b.StreamTicks(ticksCtx, s.limitSwitchPins, ticksChan, nil)
	if err != nil {
		return "", err
	}

	if err := s.m.SetPower(ctx, power, nil); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		s.logger.Infof("here ctx canceled")
		return "", ctx.Err()
	case tick := <-ticksChan:
		if err := s.m.Stop(ctx, nil); err != nil {
			return "", err
		}
		return tick.Name, nil
	}

}

func (s *simpleGantyGantry) Name() resource.Name {
	return s.name
}

// SetPosition sets the switch to the specified position.
// Position must be within the valid range for the switch type.
func (s *simpleGantyGantry) SetPosition(ctx context.Context, position uint32, extra map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	desiredState := States(position)
	switch desiredState {
	case Undefined: //  not at a limit
		return errors.New("select a different position")
	case Home: // "home" to determine limit directions. this will reconfigure
		// check if we are already at a limit, as this would break the algo
		atNegative := false
		atPositive := false
		atLimit := false
		for _, di := range s.limitSwitchPins {
			name := di.Name()
			val, err := s.pinMap[name].Get(ctx, nil)
			if err != nil {
				return err
			}
			// not at this limit switch, continue
			if !val {
				continue
			}
			atLimit = true
			if name == s.cfg.NegLimitPin {
				atNegative = true
			}
			if name == s.cfg.PosLimitPin {
				atPositive = true
			}
		}
		// if we are at a limit switch, but we don't know which, throw an error
		if atLimit && (!atNegative || !atPositive) {
			return errors.New("cannot determine which limit switch we are at, update config manually or move motor off limit")
		}
		if !atNegative {
			pin, err := s.moveUntilHit(ctx, -1*s.cfg.MotorPower)
			if err != nil {
				return err
			}
			s.cfg.NegLimitPin = pin
		}
		if !atPositive {
			pin, err := s.moveUntilHit(ctx, s.cfg.MotorPower)
			if err != nil {
				return err
			}
			s.cfg.PosLimitPin = pin
		}
		if err := vmodutils.UpdateComponentCloudAttributesFromModuleEnv(ctx, s.name, s.cfg.getConvertedAttributes(), s.logger); err != nil {
			return err
		}
		return nil

	case Negative: // go to negative limit
		pin, ok := s.pinMap[s.cfg.NegLimitPin]
		if !ok {
			return errors.New("limit pins not configured correctly, please run home first")
		}
		val, err := pin.Get(ctx, nil)
		if err != nil {
			return err
		}
		// already at pin limit, yippie
		if val {
			s.currState.Store(uint32(Negative))
			return nil
		}
		diPin, err := s.moveUntilHit(ctx, -1*s.cfg.MotorPower)
		if err != nil {
			return err
		}
		if diPin != s.cfg.NegLimitPin {
			return fmt.Errorf("error moving to negative pin, expected %v to trigger got %v. Run home again", s.cfg.NegLimitPin, diPin)
		}
		s.currState.Store(uint32(Negative))
		return nil
	case Positive: // go to positive limit
		pin, ok := s.pinMap[s.cfg.PosLimitPin]
		if !ok {
			return errors.New("limit pins not configured correctly, please run home first")
		}
		val, err := pin.Get(ctx, nil)
		if err != nil {
			return err
		}

		if val {
			// already at pin limit, yippie
			s.currState.Store(uint32(Positive))
			return nil
		}
		diPin, err := s.moveUntilHit(ctx, s.cfg.MotorPower)
		if err != nil {
			return err
		}
		if diPin != s.cfg.PosLimitPin {
			return fmt.Errorf("error moving to negative pin, expected %v to trigger got %v. Run home again", s.cfg.PosLimitPin, diPin)
		}
		s.currState.Store(uint32(Positive))
		return nil
	case CheckAgain:
		return s.updatePosition(ctx)
	}
	return fmt.Errorf("state %v(%v) not implemented", desiredState.String(), position)
}

func (s *simpleGantyGantry) updatePosition(ctx context.Context) error {
	if s.cfg.NegLimitPin == "" || s.cfg.PosLimitPin == "" {
		s.logger.Info("not fully configured, setting to undefined state")
		s.currState.Store(uint32(Undefined))
		return nil
	}
	for _, di := range s.limitSwitchPins {
		name := di.Name()
		val, err := s.pinMap[name].Get(ctx, nil)
		if err != nil {
			return err
		}
		// not at this limit switch, continue
		if !val {
			continue
		}
		if name == s.cfg.NegLimitPin {
			s.currState.Store(uint32(Negative))
			return nil
		}
		if name == s.cfg.PosLimitPin {
			s.currState.Store(uint32(Positive))
			return nil
		}
	}
	s.logger.Info("not at either limit switch")
	s.currState.Store(uint32(Undefined))
	return nil
}

// GetPosition returns the current position of the switch.
func (s *simpleGantyGantry) GetPosition(ctx context.Context, extra map[string]interface{}) (uint32, error) {
	return s.currState.Load(), nil
}

// GetNumberOfPositions returns the total number of valid positions for this switch, along with their labels.
// Labels should either be nil, empty, or the same length has the number of positions.
func (s *simpleGantyGantry) GetNumberOfPositions(ctx context.Context, extra map[string]interface{}) (uint32, []string, error) {
	if s.cfg.NegLimitPin != "" && s.cfg.PosLimitPin != "" {
		return 2, []string{Undefined.String(), Home.String()}, nil
	}

	return 5, []string{Undefined.String(), Home.String(), Negative.String(), Positive.String(), CheckAgain.String()}, nil
}

func (s *simpleGantyGantry) DoCommand(ctx context.Context, cmd map[string]interface{}) (map[string]interface{}, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := map[string]interface{}{}
	for key, value := range cmd {
		switch key {
		case "set_power":
			power, err := rdkutils.AssertType[float64](value)
			if err != nil {
				return nil, err
			}
			if power <= 0 || power > 1 {
				return nil, fmt.Errorf("power must be between 0 and 1, got %v", power)
			}
			s.cfg.MotorPower = power
		default:
			resp[key] = "unsupported key"
		}
	}
	if len(resp) == 0 {
		return nil, errors.New("do command was empty")
	}
	return resp, nil
}

func (s *simpleGantyGantry) Close(context.Context) error {
	// Put close code here
	return nil
}
